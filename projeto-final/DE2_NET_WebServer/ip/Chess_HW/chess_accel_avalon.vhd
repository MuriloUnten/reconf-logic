--------------------------------------------------------------------------------
-- chess_accel_avalon.vhd
--
-- Top-level Avalon-MM slave for the chess move-generation/validation
-- accelerator. Implements the register map from sumario.md section 4.2:
--
--   Write registers (Nios II -> hardware), all 32-bit, word-addressed:
--     0x00-0x0B  BB_BRANCAS[0..11]   6 piece bitboards x (LOW, HIGH) words
--     0x0C-0x17  BB_PRETAS[0..11]    6 piece bitboards x (LOW, HIGH) words
--     0x18       REG_ESTADO_LANCE    [3:0]   castling rights
--                                    [9:4]   en passant target square
--                                    [15:10] candidate move origin (White)
--                                    [21:16] candidate move destination
--                                    [24:22] candidate promotion piece
--     0x19       REG_CONTROLE        [0] START  [1] SOFT_RESET  [2] MODO
--
--   Read registers (hardware -> Nios II), all 32-bit:
--     0x1A       REG_STATUS          [0] DONE [1] VALID [2] CHECK
--                                    [3] CHECKMATE [4] STALEMATE
--     0x1B       REG_QTD_LANCES      legal-move count for the position just
--                                    evaluated
--     0x1C       REG_LANCE_ESCOLHIDO [5:0] origin [11:6] dest [14:12] promo
--                                    [17:15] special
--
-- Piece-type (bits 0=Pawn..5=King) and Move.Special encodings are identical
-- to client/internal/chess, so the register contents can be produced and
-- consumed directly by both the Go client (over TCP, in UCI form) and the
-- Nios II C driver (chess_hw_driver.c) without any re-mapping table.
--
-- Pipeline / timing architecture (Cyclone II EP2C35, Quartus 13.0sp1):
--   Instead of chaining apply_move() -> king_square() -> occupancy() ->
--   unrolled 7-step sliding_rays() -> is_square_attacked() -> valid_found in
--   one single clock cycle (which causes severe setup violations and dynamic
--   loop-indexing pressure in Quartus 13.0sp1), the FSM splits each step into
--   registered stages and executes sliding-ray casting iteratively at 1 square
--   per clock cycle in ST_RAY_STEP using 5-bit signed coordinates and direct
--   rank&file bit concatenation.
--------------------------------------------------------------------------------

library IEEE;
use IEEE.STD_LOGIC_1164.ALL;
use IEEE.NUMERIC_STD.ALL;
use work.chess_pkg.all;
use work.movegen_pkg.all;

entity Chess_HW is
    port (
        clk           : in  std_logic;
        reset         : in  std_logic;
        avs_address   : in  std_logic_vector(4 downto 0);
        avs_write     : in  std_logic;
        avs_writedata : in  std_logic_vector(31 downto 0);
        avs_read      : in  std_logic;
        avs_readdata  : out std_logic_vector(31 downto 0)
    );
end entity Chess_HW;

architecture rtl of Chess_HW is

    -- Word addresses (byte address / 4, WORDS addressing in Chess_HW_hw.tcl).
    constant ADDR_BB_WHITE_LO : integer := 0;
    constant ADDR_BB_WHITE_HI : integer := 11;
    constant ADDR_BB_BLACK_LO : integer := 12;
    constant ADDR_BB_BLACK_HI : integer := 23;
    constant ADDR_MOVE_STATE  : integer := 24; -- 0x18
    constant ADDR_CONTROL     : integer := 25; -- 0x19
    constant ADDR_STATUS      : integer := 26; -- 0x1A
    constant ADDR_MOVE_COUNT  : integer := 27; -- 0x1B
    constant ADDR_CHOSEN_MOVE : integer := 28; -- 0x1C

    type word_array_t is array(0 to 11) of std_logic_vector(31 downto 0);
    signal bb_white_raw     : word_array_t := (others => (others => '0'));
    signal bb_black_raw     : word_array_t := (others => (others => '0'));
    signal reg_estado_lance : std_logic_vector(31 downto 0) := (others => '0');

    signal status_reg     : std_logic_vector(4 downto 0) := (others => '0');
    signal qtd_lances_reg : std_logic_vector(31 downto 0) := (others => '0');

    -- Legal-move buffer: simple dual-port synchronous RAM (M4K block).
    type move_ram_t is array(0 to 255) of std_logic_vector(17 downto 0);
    signal move_ram   : move_ram_t;
    signal move_we    : std_logic := '0';
    signal move_waddr : unsigned(7 downto 0) := (others => '0');
    signal move_wdata : std_logic_vector(17 downto 0) := (others => '0');
    signal move_raddr : unsigned(7 downto 0) := (others => '0');
    signal move_rdata : std_logic_vector(17 downto 0);

    type state_t is (
        ST_IDLE,
        ST_SQUARE, ST_SQUARE_GEN, ST_BIT,
        ST_EVAL_APPLY, ST_EVAL_KING, ST_ATTACK_PREP, ST_RAY_STEP,
        ST_ATTACK_CHECK, ST_EVAL_COMMIT,
        ST_CASTLE_K, ST_CASTLE_K_CHK, ST_CASTLE_K1_CHK, ST_CASTLE_K2_CHK,
        ST_CASTLE_Q, ST_CASTLE_Q_CHK, ST_CASTLE_Q1_CHK, ST_CASTLE_Q2_CHK,
        ST_FINISH_PREP, ST_FINISH,
        ST_PICK_WAIT, ST_PICK_RD, ST_PICK_USE
    );
    signal state             : state_t := ST_IDLE;
    signal next_state        : state_t := ST_IDLE;
    signal ray_done_state    : state_t := ST_IDLE;
    signal attack_done_state : state_t := ST_IDLE;

    signal board_cur    : board_t;
    signal attack_board : board_t;
    signal attack_sq    : square_t := (others => '0');
    signal attacked_reg : std_logic := '0';

    -- Iterative sliding-ray engine registers (1 square per clock cycle).
    signal ray_dir     : integer range 0 to 7 := 0; -- 0..3 diag, 4..7 ortho
    signal ray_start_f : signed(4 downto 0) := (others => '0');
    signal ray_start_r : signed(4 downto 0) := (others => '0');
    signal ray_f       : signed(4 downto 0) := (others => '0');
    signal ray_r       : signed(4 downto 0) := (others => '0');
    signal ray_occ     : bitboard_t := (others => '0');
    signal ray_diag    : bitboard_t := (others => '0');
    signal ray_ortho   : bitboard_t := (others => '0');

    signal mode1      : std_logic := '0';
    signal cand_from  : square_t := (others => '0');
    signal cand_to    : square_t := (others => '0');
    signal cand_promo : unsigned(2 downto 0) := (others => '0');

    signal legal_count : unsigned(7 downto 0) := (others => '0');
    signal valid_found : std_logic := '0';
    signal chosen_move : move_t;

    signal cur_sq         : square_t := (others => '0');
    signal cur_bit        : unsigned(5 downto 0) := (others => '0');
    signal cur_pt         : integer range 0 to 5 := 0;
    signal cur_targets    : bitboard_t := (others => '0');
    signal promo_idx      : integer range 0 to 4 := 0;
    signal next_cur_sq    : square_t := (others => '0');
    signal next_cur_bit   : unsigned(5 downto 0) := (others => '0');
    signal next_promo_idx : integer range 0 to 4 := 0;

    signal eval_move : move_t;

    signal lfsr_value : std_logic_vector(7 downto 0);

begin

    u_lfsr : entity work.lfsr_selector
        generic map (WIDTH => 8)
        port map (
            clk   => clk,
            reset => reset,
            value => lfsr_value
        );

    ----------------------------------------------------------------------
    -- Register writes + pipelined move-generation FSM.
    ----------------------------------------------------------------------
    process (clk, reset)
        variable addr_i       : integer;
        variable cur_own_bb   : bitboard_array_t;
        variable v_own_occ    : bitboard_t;
        variable v_cls        : move_class_t;
        variable v_attack_own : bitboard_array_t;
        variable v_pt         : integer;
        variable v_lfsr_idx   : unsigned(7 downto 0);
        variable temp_bb      : std_logic_vector(63 downto 0);
        variable v_df         : signed(4 downto 0);
        variable v_dr         : signed(4 downto 0);
        variable v_nf         : signed(4 downto 0);
        variable v_nr         : signed(4 downto 0);
        variable v_nidx       : square_t;
    begin
        if reset = '1' then
            state             <= ST_IDLE;
            next_state        <= ST_IDLE;
            ray_done_state    <= ST_IDLE;
            attack_done_state <= ST_IDLE;
            status_reg        <= (others => '0');
            legal_count       <= (others => '0');
            valid_found       <= '0';
            bb_white_raw      <= (others => (others => '0'));
            bb_black_raw      <= (others => (others => '0'));
            reg_estado_lance  <= (others => '0');
            qtd_lances_reg    <= (others => '0');
            move_we           <= '0';
            move_waddr        <= (others => '0');
            move_wdata        <= (others => '0');
            move_raddr        <= (others => '0');
            attack_sq         <= (others => '0');
            attacked_reg      <= '0';
            ray_dir           <= 0;
            ray_start_f       <= (others => '0');
            ray_start_r       <= (others => '0');
            ray_f             <= (others => '0');
            ray_r             <= (others => '0');
            ray_occ           <= (others => '0');
            ray_diag          <= (others => '0');
            ray_ortho         <= (others => '0');
            mode1             <= '0';
            cand_from         <= (others => '0');
            cand_to           <= (others => '0');
            cand_promo        <= (others => '0');
            cur_sq            <= (others => '0');
            cur_bit           <= (others => '0');
            cur_pt            <= 0;
            cur_targets       <= (others => '0');
            promo_idx         <= 0;
            next_cur_sq       <= (others => '0');
            next_cur_bit      <= (others => '0');
            next_promo_idx    <= 0;

        elsif rising_edge(clk) then
            addr_i := to_integer(unsigned(avs_address));

            -- Single-cycle write strobe into the move buffer RAM.
            move_we <= '0';

            ------------------------------------------------------------------
            -- Plain register writes (software only writes while DONE = '1').
            ------------------------------------------------------------------
            if avs_write = '1' then
                if addr_i >= ADDR_BB_WHITE_LO and addr_i <= ADDR_BB_WHITE_HI then
                    bb_white_raw(addr_i) <= avs_writedata;
                elsif addr_i >= ADDR_BB_BLACK_LO and addr_i <= ADDR_BB_BLACK_HI then
                    bb_black_raw(addr_i - ADDR_BB_BLACK_LO) <= avs_writedata;
                elsif addr_i = ADDR_MOVE_STATE then
                    reg_estado_lance <= avs_writedata;
                end if;
            end if;

            if board_cur.side_white then
                cur_own_bb := board_cur.white;
            else
                cur_own_bb := board_cur.black;
            end if;

            case state is

                ----------------------------------------------------------
                when ST_IDLE =>
                    if avs_write = '1' and addr_i = ADDR_CONTROL then
                        if avs_writedata(1) = '1' then
                            -- SOFT_RESET: drop back to idle, clear DONE.
                            status_reg(0) <= '0';
                        elsif avs_writedata(0) = '1' then
                            -- START: latch the position and candidate move,
                            -- then begin the 64-square scan.
                            for i in 0 to 5 loop
                                temp_bb := bb_white_raw(2 * i + 1) & bb_white_raw(2 * i);
                                board_cur.white(i) <= unsigned(temp_bb);

                                temp_bb := bb_black_raw(2 * i + 1) & bb_black_raw(2 * i);
                                board_cur.black(i) <= unsigned(temp_bb);
                            end loop;
                            board_cur.castling   <= reg_estado_lance(3 downto 0);
                            board_cur.ep_square  <= unsigned(reg_estado_lance(9 downto 4));
                            board_cur.side_white <= (avs_writedata(2) = '0');

                            cand_from  <= unsigned(reg_estado_lance(15 downto 10));
                            cand_to    <= unsigned(reg_estado_lance(21 downto 16));
                            cand_promo <= unsigned(reg_estado_lance(24 downto 22));
                            mode1      <= avs_writedata(2);

                            legal_count <= (others => '0');
                            valid_found <= '0';
                            status_reg  <= (others => '0');
                            cur_sq      <= (others => '0');
                            state       <= ST_SQUARE;
                        end if;
                    end if;

                ----------------------------------------------------------
                when ST_SQUARE =>
                    v_own_occ := occupancy(cur_own_bb);
                    if v_own_occ(to_integer(cur_sq)) = '1' then
                        v_pt   := piece_type_at(cur_own_bb, cur_sq);
                        cur_pt <= v_pt;
                        if v_pt = PT_BISHOP or v_pt = PT_ROOK or v_pt = PT_QUEEN then
                            ray_occ        <= v_own_occ or occupancy(board_cur.white) or occupancy(board_cur.black);
                            ray_start_f    <= signed(resize(cur_sq(2 downto 0), 5));
                            ray_start_r    <= signed(resize(cur_sq(5 downto 3), 5));
                            ray_f          <= signed(resize(cur_sq(2 downto 0), 5));
                            ray_r          <= signed(resize(cur_sq(5 downto 3), 5));
                            ray_dir        <= 0;
                            ray_diag       <= (others => '0');
                            ray_ortho      <= (others => '0');
                            ray_done_state <= ST_SQUARE_GEN;
                            state          <= ST_RAY_STEP;
                        else
                            -- Pawns, knights and kings do not use ray masks.
                            ray_diag  <= (others => '0');
                            ray_ortho <= (others => '0');
                            state     <= ST_SQUARE_GEN;
                        end if;
                    elsif cur_sq = 63 then
                        state <= ST_CASTLE_K;
                    else
                        cur_sq <= cur_sq + 1;
                    end if;

                ----------------------------------------------------------
                when ST_SQUARE_GEN =>
                    cur_targets <= generate_targets(board_cur, cur_sq, cur_pt, ray_diag, ray_ortho);
                    cur_bit     <= (others => '0');
                    promo_idx   <= 0;
                    state       <= ST_BIT;

                ----------------------------------------------------------
                when ST_BIT =>
                    if cur_targets(to_integer(cur_bit)) = '0' then
                        promo_idx <= 0;
                        if cur_bit = 63 then
                            if cur_sq = 63 then
                                state <= ST_CASTLE_K;
                            else
                                cur_sq <= cur_sq + 1;
                                state  <= ST_SQUARE;
                            end if;
                        else
                            cur_bit <= cur_bit + 1;
                        end if;
                    else
                        v_cls := classify_move(board_cur, cur_pt, cur_sq, cur_bit);

                        if v_cls.needs_promo and promo_idx < 4 then
                            eval_move.promo   <= to_unsigned(promo_idx + 1, 3);
                            eval_move.special <= to_unsigned(SPECIAL_NORMAL, 3);
                        else
                            eval_move.promo   <= (others => '0');
                            eval_move.special <= to_unsigned(v_cls.special, 3);
                        end if;
                        eval_move.from_sq <= cur_sq;
                        eval_move.to_sq   <= cur_bit;

                        if v_cls.needs_promo and promo_idx < 3 then
                            next_cur_sq    <= cur_sq;
                            next_cur_bit   <= cur_bit;
                            next_promo_idx <= promo_idx + 1;
                            next_state     <= ST_BIT;
                        else
                            next_promo_idx <= 0;
                            if cur_bit = 63 then
                                next_cur_bit <= cur_bit;
                                if cur_sq = 63 then
                                    next_cur_sq <= cur_sq;
                                    next_state  <= ST_CASTLE_K;
                                else
                                    next_cur_sq <= cur_sq + 1;
                                    next_state  <= ST_SQUARE;
                                end if;
                            else
                                next_cur_bit <= cur_bit + 1;
                                next_cur_sq  <= cur_sq;
                                next_state   <= ST_BIT;
                            end if;
                        end if;

                        state <= ST_EVAL_APPLY;
                    end if;

                ----------------------------------------------------------
                -- Stage 1: apply eval_move and register the post-move board.
                ----------------------------------------------------------
                when ST_EVAL_APPLY =>
                    attack_board      <= apply_move(board_cur, eval_move);
                    attack_done_state <= ST_EVAL_COMMIT;
                    state             <= ST_EVAL_KING;

                ----------------------------------------------------------
                -- Stage 2: locate the moving side's king on attack_board.
                ----------------------------------------------------------
                when ST_EVAL_KING =>
                    if board_cur.side_white then
                        v_attack_own := attack_board.white;
                    else
                        v_attack_own := attack_board.black;
                    end if;
                    attack_sq <= king_square(v_attack_own);
                    state     <= ST_ATTACK_PREP;

                ----------------------------------------------------------
                -- Stage 3: initialize iterative ray casting for attack_sq.
                ----------------------------------------------------------
                when ST_ATTACK_PREP =>
                    ray_occ        <= occupancy(attack_board.white) or occupancy(attack_board.black);
                    ray_start_f    <= signed(resize(attack_sq(2 downto 0), 5));
                    ray_start_r    <= signed(resize(attack_sq(5 downto 3), 5));
                    ray_f          <= signed(resize(attack_sq(2 downto 0), 5));
                    ray_r          <= signed(resize(attack_sq(5 downto 3), 5));
                    ray_dir        <= 0;
                    ray_diag       <= (others => '0');
                    ray_ortho      <= (others => '0');
                    ray_done_state <= ST_ATTACK_CHECK;
                    state          <= ST_RAY_STEP;

                ----------------------------------------------------------
                -- Stage 4: step 1 square along 1 ray direction per cycle.
                --   dir 0..3: diagonal rays (NE, SE, NW, SW)
                --   dir 4..7: orthogonal rays (E, W, N, S)
                ----------------------------------------------------------
                when ST_RAY_STEP =>
                    case ray_dir is
                        when 0 => v_df := to_signed( 1, 5); v_dr := to_signed( 1, 5);
                        when 1 => v_df := to_signed( 1, 5); v_dr := to_signed(-1, 5);
                        when 2 => v_df := to_signed(-1, 5); v_dr := to_signed( 1, 5);
                        when 3 => v_df := to_signed(-1, 5); v_dr := to_signed(-1, 5);
                        when 4 => v_df := to_signed( 1, 5); v_dr := to_signed( 0, 5);
                        when 5 => v_df := to_signed(-1, 5); v_dr := to_signed( 0, 5);
                        when 6 => v_df := to_signed( 0, 5); v_dr := to_signed( 1, 5);
                        when others => v_df := to_signed(0, 5); v_dr := to_signed(-1, 5);
                    end case;

                    v_nf := ray_f + v_df;
                    v_nr := ray_r + v_dr;

                    -- For 5-bit signed values, bits (4 downto 3) = "00" iff 0 <= val <= 7.
                    if v_nf(4 downto 3) = "00" and v_nr(4 downto 3) = "00" then
                        v_nidx := unsigned(v_nr(2 downto 0)) & unsigned(v_nf(2 downto 0));
                        if ray_dir < 4 then
                            ray_diag <= ray_diag or sq_bit(v_nidx);
                        else
                            ray_ortho <= ray_ortho or sq_bit(v_nidx);
                        end if;

                        if ray_occ(to_integer(v_nidx)) = '1' then
                            -- First blocker hit (included in mask): advance direction.
                            if ray_dir = 7 then
                                state <= ray_done_state;
                            else
                                ray_dir <= ray_dir + 1;
                                ray_f   <= ray_start_f;
                                ray_r   <= ray_start_r;
                            end if;
                        else
                            -- Empty square: continue along current direction.
                            ray_f <= v_nf;
                            ray_r <= v_nr;
                        end if;
                    else
                        -- Off board: advance direction.
                        if ray_dir = 7 then
                            state <= ray_done_state;
                        else
                            ray_dir <= ray_dir + 1;
                            ray_f   <= ray_start_f;
                            ray_r   <= ray_start_r;
                        end if;
                    end if;

                ----------------------------------------------------------
                -- Stage 5: evaluate and register is_square_attacked().
                ----------------------------------------------------------
                when ST_ATTACK_CHECK =>
                    if is_square_attacked(attack_board, attack_sq,
                                          not board_cur.side_white,
                                          ray_diag, ray_ortho) then
                        attacked_reg <= '1';
                    else
                        attacked_reg <= '0';
                    end if;
                    state <= attack_done_state;

                ----------------------------------------------------------
                -- Stage 6: commit legal move using registered attacked_reg.
                ----------------------------------------------------------
                when ST_EVAL_COMMIT =>
                    if attacked_reg = '0' then
                        move_we    <= '1';
                        move_waddr <= legal_count;
                        move_wdata <= std_logic_vector(eval_move.special)
                                    & std_logic_vector(eval_move.promo)
                                    & std_logic_vector(eval_move.to_sq)
                                    & std_logic_vector(eval_move.from_sq);
                        legal_count <= legal_count + 1;
                        if mode1 = '0' and valid_found = '0'
                           and eval_move.from_sq = cand_from
                           and eval_move.to_sq = cand_to
                           and eval_move.promo = cand_promo then
                            valid_found <= '1';
                            chosen_move <= eval_move;
                        end if;
                    end if;

                    cur_sq    <= next_cur_sq;
                    cur_bit   <= next_cur_bit;
                    promo_idx <= next_promo_idx;
                    state     <= next_state;

                ----------------------------------------------------------
                -- Castling: test e-file, then f/g (kingside) or d/c (queenside).
                ----------------------------------------------------------
                when ST_CASTLE_K =>
                    if castle_king_ready(board_cur) then
                        attack_board <= board_cur;
                        if board_cur.side_white then
                            attack_sq <= make_square(4, 0);
                        else
                            attack_sq <= make_square(4, 7);
                        end if;
                        attack_done_state <= ST_CASTLE_K_CHK;
                        state             <= ST_ATTACK_PREP;
                    else
                        state <= ST_CASTLE_Q;
                    end if;

                when ST_CASTLE_K_CHK =>
                    if attacked_reg = '0' then
                        if board_cur.side_white then
                            attack_sq <= make_square(5, 0);
                        else
                            attack_sq <= make_square(5, 7);
                        end if;
                        attack_done_state <= ST_CASTLE_K1_CHK;
                        state             <= ST_ATTACK_PREP;
                    else
                        state <= ST_CASTLE_Q;
                    end if;

                when ST_CASTLE_K1_CHK =>
                    if attacked_reg = '0' then
                        if board_cur.side_white then
                            attack_sq <= make_square(6, 0);
                        else
                            attack_sq <= make_square(6, 7);
                        end if;
                        attack_done_state <= ST_CASTLE_K2_CHK;
                        state             <= ST_ATTACK_PREP;
                    else
                        state <= ST_CASTLE_Q;
                    end if;

                when ST_CASTLE_K2_CHK =>
                    if attacked_reg = '0' then
                        if board_cur.side_white then
                            eval_move <= (from_sq => make_square(4, 0), to_sq => make_square(6, 0),
                                          promo => (others => '0'), special => to_unsigned(SPECIAL_CASTLE_KING, 3));
                        else
                            eval_move <= (from_sq => make_square(4, 7), to_sq => make_square(6, 7),
                                          promo => (others => '0'), special => to_unsigned(SPECIAL_CASTLE_KING, 3));
                        end if;
                        next_state <= ST_CASTLE_Q;
                        state      <= ST_EVAL_APPLY;
                    else
                        state <= ST_CASTLE_Q;
                    end if;

                ----------------------------------------------------------
                when ST_CASTLE_Q =>
                    if castle_queen_ready(board_cur) then
                        attack_board <= board_cur;
                        if board_cur.side_white then
                            attack_sq <= make_square(4, 0);
                        else
                            attack_sq <= make_square(4, 7);
                        end if;
                        attack_done_state <= ST_CASTLE_Q_CHK;
                        state             <= ST_ATTACK_PREP;
                    else
                        state <= ST_FINISH_PREP;
                    end if;

                when ST_CASTLE_Q_CHK =>
                    if attacked_reg = '0' then
                        if board_cur.side_white then
                            attack_sq <= make_square(3, 0);
                        else
                            attack_sq <= make_square(3, 7);
                        end if;
                        attack_done_state <= ST_CASTLE_Q1_CHK;
                        state             <= ST_ATTACK_PREP;
                    else
                        state <= ST_FINISH_PREP;
                    end if;

                when ST_CASTLE_Q1_CHK =>
                    if attacked_reg = '0' then
                        if board_cur.side_white then
                            attack_sq <= make_square(2, 0);
                        else
                            attack_sq <= make_square(2, 7);
                        end if;
                        attack_done_state <= ST_CASTLE_Q2_CHK;
                        state             <= ST_ATTACK_PREP;
                    else
                        state <= ST_FINISH_PREP;
                    end if;

                when ST_CASTLE_Q2_CHK =>
                    if attacked_reg = '0' then
                        if board_cur.side_white then
                            eval_move <= (from_sq => make_square(4, 0), to_sq => make_square(2, 0),
                                          promo => (others => '0'), special => to_unsigned(SPECIAL_CASTLE_QUEEN, 3));
                        else
                            eval_move <= (from_sq => make_square(4, 7), to_sq => make_square(2, 7),
                                          promo => (others => '0'), special => to_unsigned(SPECIAL_CASTLE_QUEEN, 3));
                        end if;
                        next_state <= ST_FINISH_PREP;
                        state      <= ST_EVAL_APPLY;
                    else
                        state <= ST_FINISH_PREP;
                    end if;

                ----------------------------------------------------------
                -- Compute CHECK status on board_cur using the pipelined unit.
                ----------------------------------------------------------
                when ST_FINISH_PREP =>
                    attack_board      <= board_cur;
                    attack_done_state <= ST_FINISH;
                    state             <= ST_EVAL_KING;

                when ST_FINISH =>
                    status_reg(1) <= valid_found;
                    status_reg(2) <= attacked_reg;

                    if legal_count = 0 then
                        if attacked_reg = '1' then
                            status_reg(3) <= '1';
                            status_reg(4) <= '0';
                        else
                            status_reg(3) <= '0';
                            status_reg(4) <= '1';
                        end if;
                        qtd_lances_reg <= (others => '0');
                        status_reg(0)  <= '1';
                        state          <= ST_IDLE;
                    else
                        status_reg(3)  <= '0';
                        status_reg(4)  <= '0';
                        qtd_lances_reg <= std_logic_vector(resize(legal_count, 32));
                        if mode1 = '1' then
                            state <= ST_PICK_WAIT;
                        else
                            status_reg(0) <= '1';
                            state         <= ST_IDLE;
                        end if;
                    end if;

                ----------------------------------------------------------
                when ST_PICK_WAIT =>
                    v_lfsr_idx := unsigned(lfsr_value) - 1;
                    if v_lfsr_idx < legal_count then
                        move_raddr <= v_lfsr_idx;
                        state      <= ST_PICK_RD;
                    end if;

                when ST_PICK_RD =>
                    state <= ST_PICK_USE;

                when ST_PICK_USE =>
                    chosen_move.from_sq <= unsigned(move_rdata(5 downto 0));
                    chosen_move.to_sq   <= unsigned(move_rdata(11 downto 6));
                    chosen_move.promo   <= unsigned(move_rdata(14 downto 12));
                    chosen_move.special <= unsigned(move_rdata(17 downto 15));
                    status_reg(0)       <= '1';
                    state               <= ST_IDLE;

            end case;
        end if;
    end process;

    ----------------------------------------------------------------------
    -- Legal-move buffer: simple dual-port synchronous RAM (M4K block).
    ----------------------------------------------------------------------
    process (clk)
    begin
        if rising_edge(clk) then
            if move_we = '1' then
                move_ram(to_integer(move_waddr)) <= move_wdata;
            end if;
            move_rdata <= move_ram(to_integer(move_raddr));
        end if;
    end process;

    ----------------------------------------------------------------------
    -- Avalon-MM read path (1-cycle read latency, matching readWaitTime=1).
    ----------------------------------------------------------------------
    process (clk)
        variable addr_i : integer;
    begin
        if rising_edge(clk) then
            if avs_read = '1' then
                addr_i := to_integer(unsigned(avs_address));
                if addr_i >= ADDR_BB_WHITE_LO and addr_i <= ADDR_BB_WHITE_HI then
                    avs_readdata <= bb_white_raw(addr_i);
                elsif addr_i >= ADDR_BB_BLACK_LO and addr_i <= ADDR_BB_BLACK_HI then
                    avs_readdata <= bb_black_raw(addr_i - ADDR_BB_BLACK_LO);
                elsif addr_i = ADDR_MOVE_STATE then
                    avs_readdata <= reg_estado_lance;
                elsif addr_i = ADDR_STATUS then
                    avs_readdata <= (31 downto 5 => '0') & status_reg;
                elsif addr_i = ADDR_MOVE_COUNT then
                    avs_readdata <= qtd_lances_reg;
                elsif addr_i = ADDR_CHOSEN_MOVE then
                    avs_readdata <= (31 downto 18 => '0')
                                  & std_logic_vector(chosen_move.special)
                                  & std_logic_vector(chosen_move.promo)
                                  & std_logic_vector(chosen_move.to_sq)
                                  & std_logic_vector(chosen_move.from_sq);
                else
                    avs_readdata <= (others => '0');
                end if;
            end if;
        end if;
    end process;

end architecture rtl;