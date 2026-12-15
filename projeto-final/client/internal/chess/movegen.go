package chess

import "math/bits"

const (
	fileAMask uint64 = 0x0101010101010101
	fileHMask uint64 = 0x8080808080808080
	rank1Mask uint64 = 0x00000000000000FF
	rank8Mask uint64 = 0xFF00000000000000
)

var (
	knightAttacks [64]uint64
	kingAttacks   [64]uint64
	pawnAttacks   [2][64]uint64
)

func init() {
	for sq := 0; sq < 64; sq++ {
		bb := uint64(1) << sq
		// Knight attacks
		knightAttacks[sq] =
			((bb &^ (fileAMask | (fileAMask << 1))) << 6) |
				((bb &^ (fileHMask | (fileHMask >> 1))) << 10) |
				((bb &^ fileAMask) << 15) |
				((bb &^ fileHMask) << 17) |
				((bb &^ (fileHMask | (fileHMask >> 1))) >> 6) |
				((bb &^ (fileAMask | (fileAMask << 1))) >> 10) |
				((bb &^ fileHMask) >> 15) |
				((bb &^ fileAMask) >> 17)

		// King attacks
		kingAttacks[sq] =
			((bb &^ fileAMask) >> 1) |
				((bb &^ fileHMask) << 1) |
				(bb << 8) |
				(bb >> 8) |
				((bb &^ fileAMask) << 7) |
				((bb &^ fileHMask) << 9) |
				((bb &^ fileHMask) >> 7) |
				((bb &^ fileAMask) >> 9)

		// Pawn attacks
		pawnAttacks[White][sq] = ((bb &^ fileAMask) << 7) | ((bb &^ fileHMask) << 9)
		pawnAttacks[Black][sq] = ((bb &^ fileHMask) >> 7) | ((bb &^ fileAMask) >> 9)
	}
}

var (
	bishopDirs = [4][2]int{{1, 1}, {1, -1}, {-1, 1}, {-1, -1}}
	rookDirs   = [4][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}}
)

func slidingAttacks(sq Square, occ uint64, dirs [4][2]int) uint64 {
	var attacks uint64
	f0, r0 := sq.File(), sq.Rank()
	for _, d := range dirs {
		f, r := f0+d[0], r0+d[1]
		for f >= 0 && f < 8 && r >= 0 && r < 8 {
			bit := SquareFromCoords(f, r).Bit()
			attacks |= bit
			if occ&bit != 0 {
				break
			}
			f += d[0]
			r += d[1]
		}
	}
	return attacks
}

// IsSquareAttacked reports whether sq is attacked by any piece of color by.
func (b *Board) IsSquareAttacked(sq Square, by Color) bool {
	if sq >= 64 {
		return false
	}
	opp := by.Opponent()
	if pawnAttacks[opp][sq]&b.BB[by][Pawn] != 0 {
		return true
	}
	if knightAttacks[sq]&b.BB[by][Knight] != 0 {
		return true
	}
	if kingAttacks[sq]&b.BB[by][King] != 0 {
		return true
	}
	occ := b.AllOccupancy()
	diagAttackers := b.BB[by][Bishop] | b.BB[by][Queen]
	if diagAttackers != 0 && slidingAttacks(sq, occ, bishopDirs)&diagAttackers != 0 {
		return true
	}
	orthoAttackers := b.BB[by][Rook] | b.BB[by][Queen]
	if orthoAttackers != 0 && slidingAttacks(sq, occ, rookDirs)&orthoAttackers != 0 {
		return true
	}
	return false
}

// InCheck reports whether the king of color c is currently in check.
func (b *Board) InCheck(c Color) bool {
	kbb := b.BB[c][King]
	if kbb == 0 {
		return false
	}
	ksq := Square(bits.TrailingZeros64(kbb))
	return b.IsSquareAttacked(ksq, c.Opponent())
}

// LegalMoves returns all legal moves for b.SideToMove.
func (b *Board) LegalMoves() []Move {
	pseudo := b.PseudoLegalMoves()
	legal := make([]Move, 0, len(pseudo))
	us := b.SideToMove
	for _, m := range pseudo {
		cp := *b
		cp.ApplyMove(m)
		if !cp.InCheck(us) {
			legal = append(legal, m)
		}
	}
	return legal
}

// LegalMovesFrom returns all legal moves originating at sq.
func (b *Board) LegalMovesFrom(sq Square) []Move {
	all := b.LegalMoves()
	var out []Move
	for _, m := range all {
		if m.From == sq {
			out = append(out, m)
		}
	}
	return out
}

// EvaluateStatus computes the current game status and total legal moves for SideToMove.
func (b *Board) EvaluateStatus() (GameStatus, int) {
	legal := b.LegalMoves()
	inCheck := b.InCheck(b.SideToMove)
	if len(legal) == 0 {
		if inCheck {
			return StatusCheckmate, 0
		}
		return StatusStalemate, 0
	}
	if inCheck {
		return StatusCheck, len(legal)
	}
	return StatusRegular, len(legal)
}

// PseudoLegalMoves generates all pseudo-legal moves (ignoring king self-check except castling path checks).
func (b *Board) PseudoLegalMoves() []Move {
	moves := make([]Move, 0, 48)
	us := b.SideToMove
	them := us.Opponent()
	ownOcc := b.Occupancy(us)
	oppOcc := b.Occupancy(them)
	allOcc := ownOcc | oppOcc

	moves = b.appendPawnMoves(moves, us, oppOcc, allOcc)
	moves = b.appendLeaperMoves(moves, b.BB[us][Knight], ownOcc, knightAttacks[:])
	moves = b.appendSliderMoves(moves, b.BB[us][Bishop], ownOcc, allOcc, bishopDirs)
	moves = b.appendSliderMoves(moves, b.BB[us][Rook], ownOcc, allOcc, rookDirs)
	moves = b.appendSliderMoves(moves, b.BB[us][Queen], ownOcc, allOcc, bishopDirs)
	moves = b.appendSliderMoves(moves, b.BB[us][Queen], ownOcc, allOcc, rookDirs)
	moves = b.appendLeaperMoves(moves, b.BB[us][King], ownOcc, kingAttacks[:])
	moves = b.appendCastlingMoves(moves, us, allOcc)
	return moves
}

func (b *Board) appendPawnMoves(moves []Move, us Color, oppOcc, allOcc uint64) []Move {
	pawns := b.BB[us][Pawn]
	pushDir := 8
	startRank := 1
	promoRank := 7
	if us == Black {
		pushDir = -8
		startRank = 6
		promoRank = 0
	}

	for pawns != 0 {
		from := Square(bits.TrailingZeros64(pawns))
		pawns &= pawns - 1

		// Single push
		one := Square(int(from) + pushDir)
		if allOcc&one.Bit() == 0 {
			if one.Rank() == promoRank {
				moves = appendPromotions(moves, from, one)
			} else {
				moves = append(moves, Move{From: from, To: one, Promotion: NoPiece})
				// Double push
				if from.Rank() == startRank {
					two := Square(int(from) + 2*pushDir)
					if allOcc&two.Bit() == 0 {
						moves = append(moves, Move{From: from, To: two, Promotion: NoPiece, Special: SpecialDoublePush})
					}
				}
			}
		}

		// Captures
		attacks := pawnAttacks[us][from] & oppOcc
		for attacks != 0 {
			to := Square(bits.TrailingZeros64(attacks))
			attacks &= attacks - 1
			if to.Rank() == promoRank {
				moves = appendPromotions(moves, from, to)
			} else {
				moves = append(moves, Move{From: from, To: to, Promotion: NoPiece})
			}
		}

		// En passant
		if b.EnPassant < 64 && pawnAttacks[us][from]&b.EnPassant.Bit() != 0 {
			moves = append(moves, Move{From: from, To: b.EnPassant, Promotion: NoPiece, Special: SpecialEnPassant})
		}
	}
	return moves
}

func appendPromotions(moves []Move, from, to Square) []Move {
	for _, pt := range [4]PieceType{Queen, Rook, Bishop, Knight} {
		moves = append(moves, Move{From: from, To: to, Promotion: pt})
	}
	return moves
}

func (b *Board) appendLeaperMoves(moves []Move, pieces, ownOcc uint64, table []uint64) []Move {
	for pieces != 0 {
		from := Square(bits.TrailingZeros64(pieces))
		pieces &= pieces - 1
		targets := table[from] &^ ownOcc
		for targets != 0 {
			to := Square(bits.TrailingZeros64(targets))
			targets &= targets - 1
			moves = append(moves, Move{From: from, To: to, Promotion: NoPiece})
		}
	}
	return moves
}

func (b *Board) appendSliderMoves(moves []Move, pieces, ownOcc, allOcc uint64, dirs [4][2]int) []Move {
	for pieces != 0 {
		from := Square(bits.TrailingZeros64(pieces))
		pieces &= pieces - 1
		targets := slidingAttacks(from, allOcc, dirs) &^ ownOcc
		for targets != 0 {
			to := Square(bits.TrailingZeros64(targets))
			targets &= targets - 1
			moves = append(moves, Move{From: from, To: to, Promotion: NoPiece})
		}
	}
	return moves
}

func (b *Board) appendCastlingMoves(moves []Move, us Color, allOcc uint64) []Move {
	them := us.Opponent()
	if us == White {
		e1 := Square(4)
		if b.BB[White][King]&e1.Bit() == 0 {
			return moves
		}
		if b.Castling&WhiteKingSide != 0 && b.BB[White][Rook]&Square(7).Bit() != 0 {
			if allOcc&(Square(5).Bit()|Square(6).Bit()) == 0 &&
				!b.IsSquareAttacked(e1, them) &&
				!b.IsSquareAttacked(Square(5), them) &&
				!b.IsSquareAttacked(Square(6), them) {
				moves = append(moves, Move{From: e1, To: Square(6), Promotion: NoPiece, Special: SpecialCastleKing})
			}
		}
		if b.Castling&WhiteQueenSide != 0 && b.BB[White][Rook]&Square(0).Bit() != 0 {
			if allOcc&(Square(1).Bit()|Square(2).Bit()|Square(3).Bit()) == 0 &&
				!b.IsSquareAttacked(e1, them) &&
				!b.IsSquareAttacked(Square(3), them) &&
				!b.IsSquareAttacked(Square(2), them) {
				moves = append(moves, Move{From: e1, To: Square(2), Promotion: NoPiece, Special: SpecialCastleQueen})
			}
		}
	} else {
		e8 := Square(60)
		if b.BB[Black][King]&e8.Bit() == 0 {
			return moves
		}
		if b.Castling&BlackKingSide != 0 && b.BB[Black][Rook]&Square(63).Bit() != 0 {
			if allOcc&(Square(61).Bit()|Square(62).Bit()) == 0 &&
				!b.IsSquareAttacked(e8, them) &&
				!b.IsSquareAttacked(Square(61), them) &&
				!b.IsSquareAttacked(Square(62), them) {
				moves = append(moves, Move{From: e8, To: Square(62), Promotion: NoPiece, Special: SpecialCastleKing})
			}
		}
		if b.Castling&BlackQueenSide != 0 && b.BB[Black][Rook]&Square(56).Bit() != 0 {
			if allOcc&(Square(57).Bit()|Square(58).Bit()|Square(59).Bit()) == 0 &&
				!b.IsSquareAttacked(e8, them) &&
				!b.IsSquareAttacked(Square(59), them) &&
				!b.IsSquareAttacked(Square(58), them) {
				moves = append(moves, Move{From: e8, To: Square(58), Promotion: NoPiece, Special: SpecialCastleQueen})
			}
		}
	}
	return moves
}
