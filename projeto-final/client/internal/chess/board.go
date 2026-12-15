package chess

import (
	"fmt"
	"strconv"
	"strings"
)

// Board stores the full chess state using 12 64-bit bitboards (A1=bit 0 .. H8=bit 63).
type Board struct {
	BB              [2][6]uint64
	SideToMove      Color
	Castling        CastlingRights
	EnPassant       Square // target square behind the double-pushed pawn, or NoSquare
	HalfMoveClock   int
	FullMoveNumber  int
}

// NewInitialBoard returns the standard starting chess position.
func NewInitialBoard() *Board {
	b, _ := FromFEN("rnbqkbnr/pppppppp/8/8/8/8/PPPPPPPP/RNBQKBNR w KQkq - 0 1")
	return b
}

// Clone returns an independent deep copy of the board.
func (b *Board) Clone() *Board {
	cp := *b
	return &cp
}

// Occupancy returns the bitboard of all pieces for color c.
func (b *Board) Occupancy(c Color) uint64 {
	return b.BB[c][Pawn] | b.BB[c][Knight] | b.BB[c][Bishop] |
		b.BB[c][Rook] | b.BB[c][Queen] | b.BB[c][King]
}

// AllOccupancy returns the bitboard of every piece on the board.
func (b *Board) AllOccupancy() uint64 {
	return b.Occupancy(White) | b.Occupancy(Black)
}

// PieceAt returns the piece at square sq, or Piece{Type: NoPiece} if empty.
func (b *Board) PieceAt(sq Square) Piece {
	if sq >= 64 {
		return Piece{Type: NoPiece}
	}
	mask := sq.Bit()
	for c := White; c <= Black; c++ {
		for pt := Pawn; pt <= King; pt++ {
			if b.BB[c][pt]&mask != 0 {
				return Piece{Color: c, Type: pt}
			}
		}
	}
	return Piece{Type: NoPiece}
}

func (b *Board) putPiece(sq Square, c Color, pt PieceType) {
	b.BB[c][pt] |= sq.Bit()
}

func (b *Board) clearSquare(sq Square) {
	inv := ^sq.Bit()
	for c := White; c <= Black; c++ {
		for pt := Pawn; pt <= King; pt++ {
			b.BB[c][pt] &= inv
		}
	}
}

// ApplyMove executes a move on the board without legality checking (use MakeLegalMove for validated moves).
func (b *Board) ApplyMove(m Move) {
	moving := b.PieceAt(m.From)
	if moving.IsEmpty() {
		return
	}
	us := moving.Color
	them := us.Opponent()

	captured := b.PieceAt(m.To)
	isCapture := !captured.IsEmpty() || m.Special == SpecialEnPassant

	// Update halfmove clock.
	if moving.Type == Pawn || isCapture {
		b.HalfMoveClock = 0
	} else {
		b.HalfMoveClock++
	}

	// Remove piece from origin and any direct capture at destination.
	b.clearSquare(m.From)
	b.clearSquare(m.To)

	// Handle special moves.
	switch m.Special {
	case SpecialEnPassant:
		capSq := Square(int(m.To) - 8)
		if us == Black {
			capSq = Square(int(m.To) + 8)
		}
		b.clearSquare(capSq)
	case SpecialCastleKing:
		if us == White {
			b.clearSquare(SquareFromCoords(7, 0))
			b.putPiece(SquareFromCoords(5, 0), White, Rook)
		} else {
			b.clearSquare(SquareFromCoords(7, 7))
			b.putPiece(SquareFromCoords(5, 7), Black, Rook)
		}
	case SpecialCastleQueen:
		if us == White {
			b.clearSquare(SquareFromCoords(0, 0))
			b.putPiece(SquareFromCoords(3, 0), White, Rook)
		} else {
			b.clearSquare(SquareFromCoords(0, 7))
			b.putPiece(SquareFromCoords(3, 7), Black, Rook)
		}
	}

	placedType := moving.Type
	if m.Promotion != NoPiece && moving.Type == Pawn {
		placedType = m.Promotion
	}
	b.putPiece(m.To, us, placedType)

	// Update en passant square.
	if m.Special == SpecialDoublePush {
		if us == White {
			b.EnPassant = Square(int(m.From) + 8)
		} else {
			b.EnPassant = Square(int(m.From) - 8)
		}
	} else {
		b.EnPassant = NoSquare
	}

	// Update castling rights whenever kings or corner rooks move or are captured.
	b.revokeCastlingForSquare(m.From)
	b.revokeCastlingForSquare(m.To)

	if us == Black {
		b.FullMoveNumber++
	}
	b.SideToMove = them
}

func (b *Board) revokeCastlingForSquare(sq Square) {
	switch sq {
	case 0: // A1
		b.Castling &^= WhiteQueenSide
	case 4: // E1
		b.Castling &^= WhiteKingSide | WhiteQueenSide
	case 7: // H1
		b.Castling &^= WhiteKingSide
	case 56: // A8
		b.Castling &^= BlackQueenSide
	case 60: // E8
		b.Castling &^= BlackKingSide | BlackQueenSide
	case 63: // H8
		b.Castling &^= BlackKingSide
	}
}

// MakeLegalMove validates that m (matched by From, To, Promotion) is legal for the side to move and applies it.
// Returns the resolved legal Move (with Special flags populated) or an error if illegal.
func (b *Board) MakeLegalMove(m Move) (Move, error) {
	legal := b.LegalMoves()
	for _, lm := range legal {
		if lm.From == m.From && lm.To == m.To && lm.Promotion == m.Promotion {
			b.ApplyMove(lm)
			return lm, nil
		}
	}
	return Move{}, fmt.Errorf("illegal move %s", m.UCI())
}

// FromFEN parses a Forsyth-Edwards Notation string into a Board.
func FromFEN(fen string) (*Board, error) {
	fields := strings.Fields(fen)
	if len(fields) < 4 {
		return nil, fmt.Errorf("invalid FEN %q", fen)
	}
	b := &Board{EnPassant: NoSquare, FullMoveNumber: 1}

	ranks := strings.Split(fields[0], "/")
	if len(ranks) != 8 {
		return nil, fmt.Errorf("invalid FEN rank count in %q", fen)
	}
	for rIdx, rankStr := range ranks {
		rank := 7 - rIdx
		file := 0
		for _, ch := range rankStr {
			if ch >= '1' && ch <= '8' {
				file += int(ch - '0')
				continue
			}
			if file >= 8 {
				return nil, fmt.Errorf("FEN rank overflow in %q", rankStr)
			}
			c, pt, ok := pieceFromFENChar(ch)
			if !ok {
				return nil, fmt.Errorf("invalid FEN piece %q", ch)
			}
			b.putPiece(SquareFromCoords(file, rank), c, pt)
			file++
		}
		if file != 8 {
			return nil, fmt.Errorf("FEN rank incomplete in %q", rankStr)
		}
	}

	switch fields[1] {
	case "w":
		b.SideToMove = White
	case "b":
		b.SideToMove = Black
	default:
		return nil, fmt.Errorf("invalid FEN side to move %q", fields[1])
	}

	if fields[2] != "-" {
		for _, ch := range fields[2] {
			switch ch {
			case 'K':
				b.Castling |= WhiteKingSide
			case 'Q':
				b.Castling |= WhiteQueenSide
			case 'k':
				b.Castling |= BlackKingSide
			case 'q':
				b.Castling |= BlackQueenSide
			default:
				return nil, fmt.Errorf("invalid FEN castling %q", fields[2])
			}
		}
	}

	if fields[3] != "-" {
		ep, err := ParseSquare(fields[3])
		if err != nil {
			return nil, fmt.Errorf("invalid FEN en passant %q: %w", fields[3], err)
		}
		b.EnPassant = ep
	}

	if len(fields) >= 5 {
		hm, err := strconv.Atoi(fields[4])
		if err != nil {
			return nil, err
		}
		b.HalfMoveClock = hm
	}
	if len(fields) >= 6 {
		fm, err := strconv.Atoi(fields[5])
		if err != nil {
			return nil, err
		}
		b.FullMoveNumber = fm
	}
	return b, nil
}

// ToFEN serializes the board to Forsyth-Edwards Notation.
func (b *Board) ToFEN() string {
	var sb strings.Builder
	for rank := 7; rank >= 0; rank-- {
		empty := 0
		for file := 0; file < 8; file++ {
			p := b.PieceAt(SquareFromCoords(file, rank))
			if p.IsEmpty() {
				empty++
			} else {
				if empty > 0 {
					sb.WriteByte(byte('0' + empty))
					empty = 0
				}
				sb.WriteByte(pieceToFENChar(p))
			}
		}
		if empty > 0 {
			sb.WriteByte(byte('0' + empty))
		}
		if rank > 0 {
			sb.WriteByte('/')
		}
	}

	if b.SideToMove == White {
		sb.WriteString(" w ")
	} else {
		sb.WriteString(" b ")
	}

	if b.Castling == 0 {
		sb.WriteByte('-')
	} else {
		if b.Castling&WhiteKingSide != 0 {
			sb.WriteByte('K')
		}
		if b.Castling&WhiteQueenSide != 0 {
			sb.WriteByte('Q')
		}
		if b.Castling&BlackKingSide != 0 {
			sb.WriteByte('k')
		}
		if b.Castling&BlackQueenSide != 0 {
			sb.WriteByte('q')
		}
	}

	sb.WriteByte(' ')
	if b.EnPassant == NoSquare {
		sb.WriteByte('-')
	} else {
		sb.WriteString(b.EnPassant.String())
	}
	sb.WriteString(fmt.Sprintf(" %d %d", b.HalfMoveClock, b.FullMoveNumber))
	return sb.String()
}

func pieceFromFENChar(ch rune) (Color, PieceType, bool) {
	switch ch {
	case 'P':
		return White, Pawn, true
	case 'N':
		return White, Knight, true
	case 'B':
		return White, Bishop, true
	case 'R':
		return White, Rook, true
	case 'Q':
		return White, Queen, true
	case 'K':
		return White, King, true
	case 'p':
		return Black, Pawn, true
	case 'n':
		return Black, Knight, true
	case 'b':
		return Black, Bishop, true
	case 'r':
		return Black, Rook, true
	case 'q':
		return Black, Queen, true
	case 'k':
		return Black, King, true
	default:
		return White, NoPiece, false
	}
}

func pieceToFENChar(p Piece) byte {
	var ch byte
	switch p.Type {
	case Pawn:
		ch = 'P'
	case Knight:
		ch = 'N'
	case Bishop:
		ch = 'B'
	case Rook:
		ch = 'R'
	case Queen:
		ch = 'Q'
	case King:
		ch = 'K'
	}
	if p.Color == Black {
		ch += 'a' - 'A'
	}
	return ch
}
