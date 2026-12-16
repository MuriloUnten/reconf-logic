--------------------------------------------------------------------------------
-- bitboard_movegen.vhd
--
-- Move-generation and move-application logic for the chess accelerator.
-- Builds on the low-level bitboard primitives in chess_pkg.vhd to provide:
--
--   * generate_targets  - pseudo-legal destination bitboard for one piece
--                         (pawns include pushes, double pushes, captures and
--                         en passant; sliders/leapers include captures).
--   * classify_move     - decides whether a pawn destination is a double
--                         push / en passant / promotion, so the top-level
--                         FSM knows which Move.Special value to attach and
--                         whether 4 promotion variants must be enumerated.
--   * castle_king_pseudo / castle_queen_pseudo
--                       - full castling legality (rights, empty squares,
--                         king/path/destination not attacked), evaluated on
--                         the *current* board exactly like
--                         appendCastlingMoves() in movegen.go.
--   * apply_move         - pure functional board update (no legality
--                         checking), mirroring Board.ApplyMove() in
--                         client/internal/chess/board.go.
--
-- The top-level FSM (chess_accel_avalon.vhd) generates one candidate move at
-- a time, applies it with apply_move(), and then calls is_square_attacked()
-- (from chess_pkg) on the resulting board to test whether the mover's own
-- king is left in check -- exactly the same two-pass
-- "pseudo-legal then simulate" algorithm used by LegalMoves() in the Go
-- client. This also makes en-passant discovered-check pins and castling
-- correct for free, since both are just consequences of applying the move
-- fully before testing king safety.
--------------------------------------------------------------------------------

library IEEE;
use IEEE.STD_LOGIC_1164.ALL;
use IEEE.NUMERIC_STD.ALL;
use work.chess_pkg.all;

package movegen_pkg is

    type move_class_t is record
        needs_promo : boolean;
        special     : integer; -- SPECIAL_*
    end record;

    function classify_move(b : board_t; pt : integer; from_sq, to_sq : square_t) return move_class_t;
    function generate_targets(b : board_t; sq : square_t; pt : integer) return bitboard_t;

    function castle_king_pseudo(b : board_t) return boolean;
    function castle_queen_pseudo(b : board_t) return boolean;

    function revoke_castling(c : std_logic_vector(3 downto 0); sq : square_t) return std_logic_vector;
    function apply_move(b : board_t; m : move_t) return board_t;

end package movegen_pkg;

package body movegen_pkg is

    function classify_move(b : board_t; pt : integer; from_sq, to_sq : square_t) return move_class_t is
        variable res  : move_class_t;
        variable diff : integer;
    begin
        res.needs_promo := false;
        res.special     := SPECIAL_NORMAL;

        if pt = PT_PAWN then
            diff := to_integer(to_sq) - to_integer(from_sq);
            if diff = 16 or diff = -16 then
                res.special := SPECIAL_DOUBLE_PUSH;
            elsif (b.ep_square /= 0) and (to_sq = b.ep_square) then
                res.special := SPECIAL_EN_PASSANT;
            elsif (b.side_white and rank_of(to_sq) = 7) or ((not b.side_white) and rank_of(to_sq) = 0) then
                res.needs_promo := true;
            end if;
        end if;

        return res;
    end function;

    -- Pseudo-legal destination bitboard for the piece of type 'pt' standing
    -- on 'sq', for the side to move encoded in 'b'. Own-piece squares are
    -- always masked out; sliding pieces stop at (and include) the first
    -- blocker of either color, exactly like sliding_attacks() in movegen.go.
    function generate_targets(b : board_t; sq : square_t; pt : integer) return bitboard_t is
        variable own, opp         : bitboard_array_t;
        variable own_occ, opp_occ : bitboard_t;
        variable all_occ          : bitboard_t;
        variable result           : bitboard_t := (others => '0');
        variable push_dir         : integer;
        variable one_idx, two_idx : integer;
        variable start_rank       : integer;
        -- Computed once here instead of inside the PT_BISHOP/PT_ROOK/PT_QUEEN
        -- branches: VHDL functions are inlined at every call site, so calling
        -- sliding_attacks_diag/ortho separately in each branch would make
        -- Quartus build four independent ray-caster datapaths. Two is enough
        -- (and for PT_KNIGHT/PT_KING/PT_PAWN the values are simply unused).
        variable diag_att, ortho_att : bitboard_t;
    begin
        if b.side_white then
            own := b.white;
            opp := b.black;
        else
            own := b.black;
            opp := b.white;
        end if;
        own_occ := occupancy(own);
        opp_occ := occupancy(opp);
        all_occ := own_occ or opp_occ;

        diag_att  := sliding_attacks_diag(sq, all_occ);
        ortho_att := sliding_attacks_ortho(sq, all_occ);

        case pt is
            when PT_KNIGHT =>
                result := knight_attacks(sq) and not own_occ;
            when PT_KING =>
                result := king_attacks(sq) and not own_occ;
            when PT_BISHOP =>
                result := diag_att and not own_occ;
            when PT_ROOK =>
                result := ortho_att and not own_occ;
            when PT_QUEEN =>
                result := (diag_att or ortho_att) and not own_occ;
            when PT_PAWN =>
                if b.side_white then
                    push_dir   := 8;
                    start_rank := 1;
                else
                    push_dir   := -8;
                    start_rank := 6;
                end if;

                one_idx := to_integer(sq) + push_dir;
                if one_idx >= 0 and one_idx <= 63 and all_occ(one_idx) = '0' then
                    result(one_idx) := '1';
                    if rank_of(sq) = start_rank then
                        two_idx := to_integer(sq) + 2 * push_dir;
                        if two_idx >= 0 and two_idx <= 63 and all_occ(two_idx) = '0' then
                            result(two_idx) := '1';
                        end if;
                    end if;
                end if;

                -- Captures plus en passant. ep_square uses 0 as "no en
                -- passant" (NO_EN_PASSANT in chess_hw_driver.h); a genuine
                -- e.p. target is always on rank 3 or rank 6, never A1, so 0
                -- must be excluded explicitly. Without the guard, sq_bit(0)
                -- would add a phantom capture on A1 for a Black pawn standing
                -- on B2 (a diagonal move to an empty square, which is
                -- illegal and also disagrees with the Go reference, whose
                -- NoSquare is 64 and which never includes A1).
                if b.ep_square /= 0 then
                    result := result or (pawn_attacks(sq, b.side_white) and (opp_occ or sq_bit(b.ep_square)));
                else
                    result := result or (pawn_attacks(sq, b.side_white) and opp_occ);
                end if;
            when others =>
                result := (others => '0');
        end case;

        return result;
    end function;

    -- Full legality for kingside castling on the *current* board, mirroring
    -- appendCastlingMoves() in movegen.go: rights held, rook still on its
    -- corner, path squares empty, and king's current/passed-through/landing
    -- squares not attacked by the opponent.
    function castle_king_pseudo(b : board_t) return boolean is
        variable own                : bitboard_array_t;
        variable k_sq, r_sq         : square_t;
        variable pass1, pass2       : square_t;
        variable right_bit          : integer;
        variable occ                : bitboard_t;
        variable them               : boolean;
    begin
        them := not b.side_white;
        if b.side_white then
            own := b.white;
            k_sq := make_square(4, 0); r_sq := make_square(7, 0);
            pass1 := make_square(5, 0); pass2 := make_square(6, 0);
            right_bit := CR_WHITE_KING;
        else
            own := b.black;
            k_sq := make_square(4, 7); r_sq := make_square(7, 7);
            pass1 := make_square(5, 7); pass2 := make_square(6, 7);
            right_bit := CR_BLACK_KING;
        end if;

        if b.castling(right_bit) /= '1' then return false; end if;
        if own(PT_KING)(to_integer(k_sq)) /= '1' then return false; end if;
        if own(PT_ROOK)(to_integer(r_sq)) /= '1' then return false; end if;

        occ := occupancy(b.white) or occupancy(b.black);
        if occ(to_integer(pass1)) = '1' or occ(to_integer(pass2)) = '1' then return false; end if;

        if is_square_attacked(b, k_sq, them) then return false; end if;
        if is_square_attacked(b, pass1, them) then return false; end if;
        if is_square_attacked(b, pass2, them) then return false; end if;

        return true;
    end function;

    -- Full legality for queenside castling: squares b/c/d must be empty, but
    -- only c and d (plus the king's own square) must be unattacked -- the
    -- king never passes through b.
    function castle_queen_pseudo(b : board_t) return boolean is
        variable own               : bitboard_array_t;
        variable k_sq, r_sq        : square_t;
        variable s1, s2, s3        : square_t;
        variable right_bit         : integer;
        variable occ               : bitboard_t;
        variable them              : boolean;
    begin
        them := not b.side_white;
        if b.side_white then
            own := b.white;
            k_sq := make_square(4, 0); r_sq := make_square(0, 0);
            s1 := make_square(1, 0); s2 := make_square(2, 0); s3 := make_square(3, 0);
            right_bit := CR_WHITE_QUEEN;
        else
            own := b.black;
            k_sq := make_square(4, 7); r_sq := make_square(0, 7);
            s1 := make_square(1, 7); s2 := make_square(2, 7); s3 := make_square(3, 7);
            right_bit := CR_BLACK_QUEEN;
        end if;

        if b.castling(right_bit) /= '1' then return false; end if;
        if own(PT_KING)(to_integer(k_sq)) /= '1' then return false; end if;
        if own(PT_ROOK)(to_integer(r_sq)) /= '1' then return false; end if;

        occ := occupancy(b.white) or occupancy(b.black);
        if occ(to_integer(s1)) = '1' or occ(to_integer(s2)) = '1' or occ(to_integer(s3)) = '1' then
            return false;
        end if;

        if is_square_attacked(b, k_sq, them) then return false; end if;
        if is_square_attacked(b, s3, them) then return false; end if; -- d-file: king passes through
        if is_square_attacked(b, s2, them) then return false; end if; -- c-file: king lands here

        return true;
    end function;

    -- Clears castling rights whenever a king or an un-moved corner rook
    -- square is touched (as either the origin or destination of a move),
    -- mirroring revokeCastlingForSquare() in board.go.
    function revoke_castling(c : std_logic_vector(3 downto 0); sq : square_t) return std_logic_vector is
        variable r : std_logic_vector(3 downto 0) := c;
    begin
        case to_integer(sq) is
            when 0  => r(CR_WHITE_QUEEN) := '0';
            when 4  => r(CR_WHITE_KING) := '0'; r(CR_WHITE_QUEEN) := '0';
            when 7  => r(CR_WHITE_KING) := '0';
            when 56 => r(CR_BLACK_QUEEN) := '0';
            when 60 => r(CR_BLACK_KING) := '0'; r(CR_BLACK_QUEEN) := '0';
            when 63 => r(CR_BLACK_KING) := '0';
            when others => null;
        end case;
        return r;
    end function;

    -- Pure functional board update: moves the piece, resolves captures
    -- (including en passant), relocates the castling rook, applies
    -- promotion, and updates the en-passant target / castling rights.
    -- Mirrors Board.ApplyMove() in client/internal/chess/board.go. Does NOT
    -- check legality -- the caller is responsible for discarding results
    -- that leave the mover's own king in check.
    function apply_move(b : board_t; m : move_t) return board_t is
        variable nb              : board_t := b;
        variable own, opp        : bitboard_array_t;
        variable pt, placed      : integer;
        variable from_bit, to_bit : bitboard_t;
        variable cap_sq          : square_t;
        variable cap_bit         : bitboard_t;
        variable special_i       : integer;
    begin
        if b.side_white then
            own := b.white;
            opp := b.black;
        else
            own := b.black;
            opp := b.white;
        end if;

        pt       := piece_type_at(own, m.from_sq);
        from_bit := sq_bit(m.from_sq);
        to_bit   := sq_bit(m.to_sq);
        special_i := to_integer(m.special);

        -- Remove the moving piece from its origin, and any piece (own
        -- bookkeeping aside) sitting on the destination square.
        for i in 0 to 5 loop
            own(i) := own(i) and not from_bit and not to_bit;
            opp(i) := opp(i) and not to_bit;
        end loop;

        if special_i = SPECIAL_EN_PASSANT then
            if b.side_white then
                cap_sq := m.to_sq - 8;
            else
                cap_sq := m.to_sq + 8;
            end if;
            cap_bit := sq_bit(cap_sq);
            for i in 0 to 5 loop
                opp(i) := opp(i) and not cap_bit;
            end loop;
        elsif special_i = SPECIAL_CASTLE_KING then
            if b.side_white then
                own(PT_ROOK) := (own(PT_ROOK) and not sq_bit(make_square(7, 0))) or sq_bit(make_square(5, 0));
            else
                own(PT_ROOK) := (own(PT_ROOK) and not sq_bit(make_square(7, 7))) or sq_bit(make_square(5, 7));
            end if;
        elsif special_i = SPECIAL_CASTLE_QUEEN then
            if b.side_white then
                own(PT_ROOK) := (own(PT_ROOK) and not sq_bit(make_square(0, 0))) or sq_bit(make_square(3, 0));
            else
                own(PT_ROOK) := (own(PT_ROOK) and not sq_bit(make_square(0, 7))) or sq_bit(make_square(3, 7));
            end if;
        end if;

        placed := pt;
        if pt = PT_PAWN and to_integer(m.promo) /= 0 then
            placed := to_integer(m.promo);
        end if;
        own(placed) := own(placed) or to_bit;

        if special_i = SPECIAL_DOUBLE_PUSH then
            if b.side_white then
                nb.ep_square := m.from_sq + 8;
            else
                nb.ep_square := m.from_sq - 8;
            end if;
        else
            nb.ep_square := to_unsigned(0, 6);
        end if;

        nb.castling := b.castling;
        nb.castling := revoke_castling(nb.castling, m.from_sq);
        nb.castling := revoke_castling(nb.castling, m.to_sq);

        if b.side_white then
            nb.white := own;
            nb.black := opp;
        else
            nb.black := own;
            nb.white := opp;
        end if;
        nb.side_white := not b.side_white;

        return nb;
    end function;

end package body movegen_pkg;
