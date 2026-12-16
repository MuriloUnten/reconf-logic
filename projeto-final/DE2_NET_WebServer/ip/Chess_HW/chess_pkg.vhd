--------------------------------------------------------------------------------
-- chess_pkg.vhd
--
-- Low-level bitboard primitives shared by the chess move-generation hardware
-- (bitboard_movegen.vhd) and the Avalon-MM top level (chess_accel_avalon.vhd).
--
-- A chess position is represented exactly as in the Go client
-- (client/internal/chess): twelve 64-bit bitboards (six piece types per
-- color, bit 0 = A1 .. bit 63 = H8). Keeping the same square numbering,
-- piece-type encoding and move-special encoding as the client means the
-- 32-bit register map in sumario.md can be produced/consumed by both sides
-- without any extra translation layer.
--
-- The attack-mask formulas (knight/king/pawn) are the direct hardware
-- translation of the masked-shift tricks used in
-- client/internal/chess/movegen.go, so that this implementation can be
-- cross-checked line by line against the already-tested Go reference.
--------------------------------------------------------------------------------

library IEEE;
use IEEE.STD_LOGIC_1164.ALL;
use IEEE.NUMERIC_STD.ALL;

package chess_pkg is

    subtype bitboard_t is unsigned(63 downto 0);
    subtype square_t   is unsigned(5 downto 0); -- 0 .. 63

    -- Piece-type encoding (matches client/internal/chess.PieceType).
    constant PT_PAWN   : integer := 0;
    constant PT_KNIGHT : integer := 1;
    constant PT_BISHOP : integer := 2;
    constant PT_ROOK   : integer := 3;
    constant PT_QUEEN  : integer := 4;
    constant PT_KING   : integer := 5;

    -- Six bitboards (one per piece type) for a single color.
    type bitboard_array_t is array(0 to 5) of bitboard_t;

    -- Special-move encoding (matches client/internal/chess.MoveSpecial).
    constant SPECIAL_NORMAL       : integer := 0;
    constant SPECIAL_DOUBLE_PUSH  : integer := 1;
    constant SPECIAL_EN_PASSANT   : integer := 2;
    constant SPECIAL_CASTLE_KING  : integer := 3;
    constant SPECIAL_CASTLE_QUEEN : integer := 4;

    -- Castling-rights bit positions within REG_ESTADO_LANCE[3:0].
    constant CR_WHITE_KING  : integer := 0;
    constant CR_WHITE_QUEEN : integer := 1;
    constant CR_BLACK_KING  : integer := 2;
    constant CR_BLACK_QUEEN : integer := 3;

    type move_t is record
        from_sq : square_t;
        to_sq   : square_t;
        promo   : unsigned(2 downto 0); -- 0 = none, else PT_KNIGHT..PT_QUEEN
        special : unsigned(2 downto 0); -- SPECIAL_*
    end record;

    -- Full position as loaded from the write-register file at START time.
    -- side_white = true means White is the side whose moves are being
    -- generated/validated in this run (i.e. REG_CONTROLE.MODO = '0').
    type board_t is record
        white      : bitboard_array_t;
        black      : bitboard_array_t;
        castling   : std_logic_vector(3 downto 0);
        ep_square  : square_t; -- sentinel 0 ("A1") means "no en passant target"
        side_white : boolean;
    end record;

    function sq_bit(sq : square_t) return bitboard_t;
    function file_of(sq : square_t) return integer;
    function rank_of(sq : square_t) return integer;
    function make_square(file_idx : integer; rank : integer) return square_t;

    function occupancy(bb : bitboard_array_t) return bitboard_t;
    function piece_type_at(bb : bitboard_array_t; sq : square_t) return integer;
    function king_square(bb : bitboard_array_t) return square_t;

    function knight_attacks(sq : square_t) return bitboard_t;
    function king_attacks(sq : square_t) return bitboard_t;
    function pawn_attacks(sq : square_t; white : boolean) return bitboard_t;

    function sliding_attacks_diag(sq : square_t; occ : bitboard_t) return bitboard_t;
    function sliding_attacks_ortho(sq : square_t; occ : bitboard_t) return bitboard_t;

    -- True if 'sq' is attacked by any piece of the side indicated by
    -- 'by_white'. The slider attack masks for 'sq' are passed in so the
    -- synthesiser builds only one pair of sliding-ray generators for the
    -- whole accelerator (shared with generate_targets via the FSM).
    function is_square_attacked(b : board_t; sq : square_t; by_white : boolean;
                                diag_att, ortho_att : bitboard_t) return boolean;

end package chess_pkg;

package body chess_pkg is

    constant FILE_A : bitboard_t := x"0101010101010101";
    constant FILE_H : bitboard_t := x"8080808080808080";

    function sq_bit(sq : square_t) return bitboard_t is
        variable r : bitboard_t := (others => '0');
    begin
        r(to_integer(sq)) := '1';
        return r;
    end function;

    function file_of(sq : square_t) return integer is
    begin
        return to_integer(sq) mod 8;
    end function;

    function rank_of(sq : square_t) return integer is
    begin
        return to_integer(sq) / 8;
    end function;

    function make_square(file_idx : integer; rank : integer) return square_t is
    begin
        return to_unsigned(rank * 8 + file_idx, 6);
    end function;

    function occupancy(bb : bitboard_array_t) return bitboard_t is
        variable r : bitboard_t := (others => '0');
    begin
        for i in 0 to 5 loop
            r := r or bb(i);
        end loop;
        return r;
    end function;

    -- Returns the piece-type index (0..5) of the piece occupying 'sq' in the
    -- given single-color bitboard array, or -1 if the square is empty.
    function piece_type_at(bb : bitboard_array_t; sq : square_t) return integer is
    begin
        for i in 0 to 5 loop
            if bb(i)(to_integer(sq)) = '1' then
                return i;
            end if;
        end loop;
        return -1;
    end function;

    -- Lowest-indexed set bit of the King bitboard (there is always exactly
    -- one king per side in any reachable position).
    function king_square(bb : bitboard_array_t) return square_t is
    begin
        for i in 0 to 63 loop
            if bb(PT_KING)(i) = '1' then
                return to_unsigned(i, 6);
            end if;
        end loop;
        return to_unsigned(0, 6);
    end function;

    -- Direct hardware translation of movegen.go's knightAttacks[sq] formula.
    function knight_attacks(sq : square_t) return bitboard_t is
        variable bb  : bitboard_t := (others => '0');
        variable fa1 : bitboard_t;
        variable fh1 : bitboard_t;
    begin
        bb(to_integer(sq)) := '1';
        fa1 := FILE_A or shift_left(FILE_A, 1); -- files A and B
        fh1 := FILE_H or shift_right(FILE_H, 1); -- files H and G
        return shift_left(bb and not fa1, 6)
             or shift_left(bb and not fh1, 10)
             or shift_left(bb and not FILE_A, 15)
             or shift_left(bb and not FILE_H, 17)
             or shift_right(bb and not fh1, 6)
             or shift_right(bb and not fa1, 10)
             or shift_right(bb and not FILE_H, 15)
             or shift_right(bb and not FILE_A, 17);
    end function;

    -- Direct hardware translation of movegen.go's kingAttacks[sq] formula.
    function king_attacks(sq : square_t) return bitboard_t is
        variable bb : bitboard_t := (others => '0');
    begin
        bb(to_integer(sq)) := '1';
        return shift_right(bb and not FILE_A, 1)
             or shift_left(bb and not FILE_H, 1)
             or shift_left(bb, 8)
             or shift_right(bb, 8)
             or shift_left(bb and not FILE_A, 7)
             or shift_left(bb and not FILE_H, 9)
             or shift_right(bb and not FILE_H, 7)
             or shift_right(bb and not FILE_A, 9);
    end function;

    -- Direct hardware translation of movegen.go's pawnAttacks[color][sq].
    function pawn_attacks(sq : square_t; white : boolean) return bitboard_t is
        variable bb : bitboard_t := (others => '0');
    begin
        bb(to_integer(sq)) := '1';
        if white then
            return shift_left(bb and not FILE_A, 7) or shift_left(bb and not FILE_H, 9);
        else
            return shift_right(bb and not FILE_H, 7) or shift_right(bb and not FILE_A, 9);
        end if;
    end function;

    -- Generic ray-casting slider, mirrors movegen.go's slidingAttacks(): walks
    -- each of the four given (df, dr) directions square by square, including
    -- (and stopping at) the first occupied square in that direction.
    function sliding_rays(sq : square_t; occ : bitboard_t;
                          df0, dr0, df1, dr1, df2, dr2, df3, dr3 : integer) return bitboard_t is
        variable result  : bitboard_t := (others => '0');
        variable f0, r0  : integer;
        variable f, r    : integer;
        variable df, dr  : integer;
        variable blocked : boolean;
    begin
        f0 := file_of(sq);
        r0 := rank_of(sq);
        for d in 0 to 3 loop
            case d is
                when 0 => df := df0; dr := dr0;
                when 1 => df := df1; dr := dr1;
                when 2 => df := df2; dr := dr2;
                when others => df := df3; dr := dr3;
            end case;
            f := f0 + df;
            r := r0 + dr;
            blocked := false;
            for step in 1 to 7 loop
                if (not blocked) and f >= 0 and f <= 7 and r >= 0 and r <= 7 then
                    result(r * 8 + f) := '1';
                    if occ(r * 8 + f) = '1' then
                        blocked := true;
                    end if;
                    f := f + df;
                    r := r + dr;
                else
                    blocked := true;
                end if;
            end loop;
        end loop;
        return result;
    end function;

    function sliding_attacks_diag(sq : square_t; occ : bitboard_t) return bitboard_t is
    begin
        return sliding_rays(sq, occ, 1, 1, 1, -1, -1, 1, -1, -1);
    end function;

    function sliding_attacks_ortho(sq : square_t; occ : bitboard_t) return bitboard_t is
    begin
        return sliding_rays(sq, occ, 1, 0, -1, 0, 0, 1, 0, -1);
    end function;

    function is_square_attacked(b : board_t; sq : square_t; by_white : boolean;
                                diag_att, ortho_att : bitboard_t) return boolean is
        variable attackers       : bitboard_array_t;
        variable diag_attackers  : bitboard_t;
        variable ortho_attackers : bitboard_t;
    begin
        if by_white then
            attackers := b.white;
        else
            attackers := b.black;
        end if;

        -- A pawn of color 'by_white' attacks 'sq' iff 'sq' lies on one of the
        -- squares an OPPOSITE-color pawn standing on 'sq' would itself attack
        -- (the capture directions are mirrored) -- same reciprocity trick as
        -- IsSquareAttacked() in movegen.go.
        if (pawn_attacks(sq, not by_white) and attackers(PT_PAWN)) /= 0 then
            return true;
        end if;
        if (knight_attacks(sq) and attackers(PT_KNIGHT)) /= 0 then
            return true;
        end if;
        if (king_attacks(sq) and attackers(PT_KING)) /= 0 then
            return true;
        end if;

        diag_attackers  := attackers(PT_BISHOP) or attackers(PT_QUEEN);
        if diag_attackers /= 0 and (diag_att and diag_attackers) /= 0 then
            return true;
        end if;
        ortho_attackers := attackers(PT_ROOK) or attackers(PT_QUEEN);
        if ortho_attackers /= 0 and (ortho_att and ortho_attackers) /= 0 then
            return true;
        end if;

        return false;
    end function;

end package body chess_pkg;
