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
-- MODO selects whose legal moves are generated for the *current* contents of
-- the BB_BRANCAS/BB_PRETAS registers: MODO=0 generates/validates White's
-- moves (and checks the submitted candidate against them); MODO=1 generates
-- Black's moves and additionally picks one at random via the free-running
-- LFSR. In both modes REG_QTD_LANCES and REG_STATUS describe the position
-- actually scanned (the side picked by MODO), matching how
-- LocalSimulator.SubmitMove() in client/internal/netclient/local_sim.go
-- uses EvaluateStatus()/LegalMoves() on the Go reference implementation:
-- the Nios II software is expected to run this twice per turn (once in
-- MODO=0 to validate White's move, once in MODO=1 to answer for Black),
-- exactly as local_sim.go does for the two sides.
--
-- NOTE: REG_LANCE_ESCOLHIDO always reflects the *last move actually applied*
-- by this run, with its Special field resolved by hardware: in MODO=0, once
-- VALID is set, it is the just-validated White move (so the Nios software
-- never has to re-derive castling/en-passant bookkeeping in C); in MODO=1 it
-- is the LFSR-selected Black move. This is a small, deliberate extension of
-- the literal sumario.md wording (which only describes it for MODO=1) kept
-- for symmetry -- see software/chess_server/chess_hw_driver.c.
--
-- Internally the FSM scans all 64 squares sequentially and, for each one,
-- enumerates pseudo-legal target squares one bit at a time (see
-- bitboard_movegen.vhd / chess_pkg.vhd for the per-piece generation and the
-- apply-then-check-king-safety legality test). This keeps the combinational
-- logic reused across up to ~4096 clock cycles instead of being replicated
-- 64x64 times, which would be far too large and slow to synthesize on the
-- Cyclone II EP2C35 on the DE2 board.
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
    signal bb_white_raw : word_array_t := (others => (others => '0'));
    signal bb_black_raw : word_array_t := (others => (others => '0'));
    signal reg_estado_lance : std_logic_vector(31 downto 0) := (others => '0');

    signal status_reg     : std_logic_vector(4 downto 0) := (others => '0');
    signal qtd_lances_reg : std_logic_vector(31 downto 0) := (others => '0');

    -- Legal-move buffer. Stored in a simple dual-port synchronous array so
    -- Quartus infers a single M4K block instead of 256*18 registers plus a
    -- 256:1 combinational read mux (which used to cost ~6k LEs; the 256
    -- entries are kept because the theoretical maximum legal moves is 218).
    type move_ram_t is array(0 to 255) of std_logic_vector(17 downto 0);
    signal move_ram   : move_ram_t;
    signal move_we    : std_logic := '0';
    signal move_waddr : unsigned(7 downto 0) := (others => '0');
    signal move_wdata : std_logic_vector(17 downto 0) := (others => '0');
    signal move_raddr : unsigned(7 downto 0) := (others => '0');
    signal move_rdata : std_logic_vector(17 downto 0);

    type state_t is (
        ST_IDLE, ST_SQUARE, ST_BIT, ST_EVAL,
        ST_CASTLE_K, ST_CASTLE_K1, ST_CASTLE_K2,
        ST_CASTLE_Q, ST_CASTLE_Q1, ST_CASTLE_Q2, ST_FINISH,
        ST_PICK_WAIT, ST_PICK_RD, ST_PICK_USE
    );
    signal state      : state_t := ST_IDLE;
    signal next_state : state_t := ST_IDLE;

    signal board_cur : board_t;
    signal mode1     : std_logic := '0';
    signal cand_from  : square_t := (others => '0');
    signal cand_to    : square_t := (others => '0');
    signal cand_promo : unsigned(2 downto 0) := (others => '0');

    signal legal_count   : unsigned(7 downto 0) := (others => '0');
    signal valid_found   : std_logic := '0';
    signal chosen_move   : move_t;

    signal cur_sq      : square_t := (others => '0');
    signal cur_bit     : unsigned(5 downto 0) := (others => '0');
    signal cur_pt      : integer range 0 to 5 := 0;
    signal cur_targets : bitboard_t := (others => '0');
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
    -- Register writes + move-generation FSM.
    ----------------------------------------------------------------------
    process (clk, reset)
        variable addr_i     : integer;
        variable cur_own_bb : bitboard_array_t;
        variable v_cls      : move_class_t;
        variable v_result_b : board_t;
        variable v_attack_b : board_t;
        variable v_attack_own : bitboard_array_t;
        variable v_attack_sq : square_t;
        variable v_ray_sq   : square_t;
        variable v_ray_occ  : bitboard_t;
        variable v_diag     : bitboard_t;
        variable v_ortho    : bitboard_t;
        variable v_attacked : boolean;
        variable v_pt       : integer;
        variable v_check    : boolean;
        variable v_lfsr_idx : unsigned(7 downto 0);
		variable temp_bb : std_logic_vector(63 downto 0);
    begin
        if reset = '1' then
            state         <= ST_IDLE;
            status_reg    <= (others => '0');
            legal_count   <= (others => '0');
            valid_found   <= '0';
            bb_white_raw  <= (others => (others => '0'));
            bb_black_raw  <= (others => (others => '0'));
            reg_estado_lance <= (others => '0');
            qtd_lances_reg   <= (others => '0');
            move_we       <= '0';
            move_waddr    <= (others => '0');
            move_wdata    <= (others => '0');
            move_raddr    <= (others => '0');

        elsif rising_edge(clk) then
            addr_i := to_integer(unsigned(avs_address));

            -- Single-cycle write strobe into the move buffer RAM.
            move_we <= '0';

            ------------------------------------------------------------------
            -- Plain register writes (always accepted; software only writes
            -- these while REG_STATUS.DONE = '1', i.e. the FSM is idle).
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

            ------------------------------------------------------------------
            -- 'cur_own_bb' is only meaningful once board_cur is loaded, but
            -- computing it unconditionally keeps the state-dependent code
            -- below (ST_SQUARE, ST_FINISH) simple.
            ------------------------------------------------------------------
            if board_cur.side_white then
                cur_own_bb := board_cur.white;
            else
                cur_own_bb := board_cur.black;
            end if;

            ------------------------------------------------------------------
            -- One shared sliding-ray pair (diag/ortho) and one shared
            -- attacker evaluation per cycle. VHDL functions are inlined per
            -- call site, so the old design built a separate pair of ray
            -- generators for generate_targets plus every is_square_attacked
            -- call (16 ray-caster copies). Now the FSM sequences target
            -- generation, king-safety, castling and check over different
            -- states and feeds a muxed board/square into one ray-caster pair.
            ------------------------------------------------------------------
            if state = ST_SQUARE or state = ST_EVAL
               or state = ST_CASTLE_K or state = ST_CASTLE_K1
               or state = ST_CASTLE_K2 or state = ST_CASTLE_Q
               or state = ST_CASTLE_Q1 or state = ST_CASTLE_Q2
               or state = ST_FINISH then
                v_attack_b := board_cur;
                if state = ST_EVAL then
                    v_result_b := apply_move(board_cur, eval_move);
                    v_attack_b := v_result_b;
                end if;

                if state = ST_SQUARE then
                    v_ray_sq := cur_sq;
                else
                    -- Own pieces are always the side that is moving in this
                    -- run, both on board_cur and on the post-move board
                    -- (whose side_white has been flipped by apply_move).
                    if board_cur.side_white then
                        v_attack_own := v_attack_b.white;
                    else
                        v_attack_own := v_attack_b.black;
                    end if;
                    v_attack_sq := king_square(v_attack_own);

                    -- Castling checks override the target square: first the
                    -- king's home square e, then the intermediate/destination
                    -- files.
                    case state is
                        when ST_CASTLE_K | ST_CASTLE_Q =>
                            if board_cur.side_white then
                                v_attack_sq := make_square(4, 0);
                            else
                                v_attack_sq := make_square(4, 7);
                            end if;
                        when ST_CASTLE_K1 => -- f-file
                            if board_cur.side_white then
                                v_attack_sq := make_square(5, 0);
                            else
                                v_attack_sq := make_square(5, 7);
                            end if;
                        when ST_CASTLE_K2 => -- g-file
                            if board_cur.side_white then
                                v_attack_sq := make_square(6, 0);
                            else
                                v_attack_sq := make_square(6, 7);
                            end if;
                        when ST_CASTLE_Q1 => -- d-file
                            if board_cur.side_white then
                                v_attack_sq := make_square(3, 0);
                            else
                                v_attack_sq := make_square(3, 7);
                            end if;
                        when ST_CASTLE_Q2 => -- c-file
                            if board_cur.side_white then
                                v_attack_sq := make_square(2, 0);
                            else
                                v_attack_sq := make_square(2, 7);
                            end if;
                        when others =>
                            null;
                    end case;
                    v_ray_sq := v_attack_sq;
                end if;

                v_ray_occ := occupancy(v_attack_b.white) or occupancy(v_attack_b.black);
                v_diag    := sliding_attacks_diag(v_ray_sq, v_ray_occ);
                v_ortho   := sliding_attacks_ortho(v_ray_sq, v_ray_occ);

                if state = ST_SQUARE then
                    v_attacked := false;
                else
                    v_attacked := is_square_attacked(v_attack_b, v_attack_sq,
                                                     not board_cur.side_white,
                                                     v_diag, v_ortho);
                end if;
            else
                v_attacked := false;
                v_diag     := (others => '0');
                v_ortho    := (others => '0');
                v_ray_sq   := (others => '0');
                v_ray_occ  := (others => '0');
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
                    if occupancy(cur_own_bb)(to_integer(cur_sq)) = '1' then
                        v_pt        := piece_type_at(cur_own_bb, cur_sq);
                        cur_pt      <= v_pt;
                        cur_targets <= generate_targets(board_cur, cur_sq, v_pt, v_diag, v_ortho);
                        cur_bit     <= (others => '0');
                        promo_idx   <= 0;
                        state       <= ST_BIT;
                    elsif cur_sq = 63 then
                        state <= ST_CASTLE_K;
                    else
                        cur_sq <= cur_sq + 1;
                    end if;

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
                            eval_move.promo <= to_unsigned(promo_idx + 1, 3);
                            eval_move.special <= to_unsigned(SPECIAL_NORMAL, 3);
                        else
                            eval_move.promo <= (others => '0');
                            eval_move.special <= to_unsigned(v_cls.special, 3);
                        end if;
                        eval_move.from_sq <= cur_sq;
                        eval_move.to_sq   <= cur_bit;

                        if v_cls.needs_promo and promo_idx < 3 then
                            -- More promotion variants remain for this bit.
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

                        state <= ST_EVAL;
                    end if;

                ----------------------------------------------------------
                when ST_EVAL =>
                    if not v_attacked then
                        -- Store the move as {special, promo, to_sq, from_sq}
                        -- in the RAM; the write actually lands one cycle
                        -- later (see the dedicated RAM process below), long
                        -- before the selection states read it back.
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
                when ST_CASTLE_K =>
                    -- Structural kingside test; v_attacked is the king's
                    -- home square e-file test (structural guarantees the
                    -- king is there when this branch succeeds).
                    if castle_king_ready(board_cur) and not v_attacked then
                        state <= ST_CASTLE_K1;
                    else
                        state <= ST_CASTLE_Q;
                    end if;

                when ST_CASTLE_K1 =>
                    -- f-file: king passes through / rook crosses it.
                    if not v_attacked then
                        state <= ST_CASTLE_K2;
                    else
                        state <= ST_CASTLE_Q;
                    end if;

                when ST_CASTLE_K2 =>
                    -- g-file: king's destination.
                    if not v_attacked then
                        if board_cur.side_white then
                            eval_move <= (from_sq => make_square(4, 0), to_sq => make_square(6, 0),
                                          promo => (others => '0'), special => to_unsigned(SPECIAL_CASTLE_KING, 3));
                        else
                            eval_move <= (from_sq => make_square(4, 7), to_sq => make_square(6, 7),
                                          promo => (others => '0'), special => to_unsigned(SPECIAL_CASTLE_KING, 3));
                        end if;
                        next_state <= ST_CASTLE_Q;
                        state      <= ST_EVAL;
                    else
                        state <= ST_CASTLE_Q;
                    end if;

                ----------------------------------------------------------
                when ST_CASTLE_Q =>
                    if castle_queen_ready(board_cur) and not v_attacked then
                        state <= ST_CASTLE_Q1;
                    else
                        state <= ST_FINISH;
                    end if;

                when ST_CASTLE_Q1 =>
                    -- d-file: king passes through.
                    if not v_attacked then
                        state <= ST_CASTLE_Q2;
                    else
                        state <= ST_FINISH;
                    end if;

                when ST_CASTLE_Q2 =>
                    -- c-file: king's destination (b-file never attacked-checked).
                    if not v_attacked then
                        if board_cur.side_white then
                            eval_move <= (from_sq => make_square(4, 0), to_sq => make_square(2, 0),
                                          promo => (others => '0'), special => to_unsigned(SPECIAL_CASTLE_QUEEN, 3));
                        else
                            eval_move <= (from_sq => make_square(4, 7), to_sq => make_square(2, 7),
                                          promo => (others => '0'), special => to_unsigned(SPECIAL_CASTLE_QUEEN, 3));
                        end if;
                        next_state <= ST_FINISH;
                        state      <= ST_EVAL;
                    else
                        state <= ST_FINISH;
                    end if;

                ----------------------------------------------------------
                when ST_FINISH =>
                    -- v_attacked was computed above for board_cur's own king
                    -- (state ST_FINISH selects cur_own_bb via king_square).
                    -- The CHECK bit and CHECKMATE/STALEMATE derivation below
                    -- therefore agree.
                    v_check := v_attacked;

                    status_reg(1) <= valid_found;
                    if v_check then
                        status_reg(2) <= '1';
                    else
                        status_reg(2) <= '0';
                    end if;

                    if legal_count = 0 then
                        if v_check then
                            status_reg(3) <= '1';
                            status_reg(4) <= '0';
                        else
                            status_reg(3) <= '0';
                            status_reg(4) <= '1';
                        end if;
                        qtd_lances_reg <= (others => '0');
                        status_reg(0) <= '1';
                        state <= ST_IDLE;
                    else
                        status_reg(3) <= '0';
                        status_reg(4) <= '0';
                        qtd_lances_reg <= std_logic_vector(resize(legal_count, 32));
                        if mode1 = '1' then
                            -- Uniformly pick one of the legal moves using
                            -- rejection sampling on the free-running LFSR
                            -- instead of a variable 'mod' (which would infer
                            -- a hardware divider). ST_PICK_WAIT keeps
                            -- sampling until the value falls in range.
                            state <= ST_PICK_WAIT;
                        else
                            status_reg(0) <= '1';
                            state <= ST_IDLE;
                        end if;
                    end if;

                ----------------------------------------------------------
                when ST_PICK_WAIT =>
                    -- Replaces the old 'sel_idx <= lfsr_value mod legal_count'
                    -- (which inferred a variable divider). The LFSR is
                    -- maximal-length and seeded with 0x01, so it never
                    -- produces 0; (value - 1) therefore ranges over 0..254 and
                    -- maps one-to-one onto indices 0..legal_count-1 for any
                    -- legal_count in 1..218. Values outside the range are
                    -- rejected and a new sample is taken on the next cycle.
                    v_lfsr_idx := unsigned(lfsr_value) - 1;
                    if v_lfsr_idx < legal_count then
                        move_raddr <= v_lfsr_idx;
                        state      <= ST_PICK_RD;
                    end if;

                ----------------------------------------------------------
                when ST_PICK_RD =>
                    -- One cycle for the synchronous RAM read to land.
                    state <= ST_PICK_USE;

                ----------------------------------------------------------
                when ST_PICK_USE =>
                    chosen_move.from_sq <= unsigned(move_rdata(5 downto 0));
                    chosen_move.to_sq   <= unsigned(move_rdata(11 downto 6));
                    chosen_move.promo   <= unsigned(move_rdata(14 downto 12));
                    chosen_move.special <= unsigned(move_rdata(17 downto 15));
                    status_reg(0) <= '1';
                    state <= ST_IDLE;

            end case;
        end if;
    end process;

    ----------------------------------------------------------------------
    -- Legal-move buffer: simple dual-port synchronous RAM (one write port,
    -- one read port). Deliberately has no reset on move_ram/move_rdata so
    -- Quartus can infer a single M4K block; the FSM never reads an entry
    -- that was not written during the current scan.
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
    -- Avalon-MM read path (1-cycle read latency, matching readWaitTime=1
    -- in Chess_HW_hw.tcl).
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
