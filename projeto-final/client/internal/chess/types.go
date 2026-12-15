package chess

import "fmt"

// Color represents a side in chess.
type Color uint8

const (
	White Color = 0
	Black Color = 1
)

// Opponent returns the opposite color.
func (c Color) Opponent() Color {
	if c == White {
		return Black
	}
	return White
}

func (c Color) String() string {
	if c == White {
		return "White"
	}
	return "Black"
}

// PieceType identifies the kind of chess piece, ordered to match the project bitboard specification.
type PieceType uint8

const (
	Pawn PieceType = iota
	Knight
	Bishop
	Rook
	Queen
	King
	NoPiece PieceType = 255
)

func (p PieceType) String() string {
	switch p {
	case Pawn:
		return "P"
	case Knight:
		return "N"
	case Bishop:
		return "B"
	case Rook:
		return "R"
	case Queen:
		return "Q"
	case King:
		return "K"
	default:
		return ""
	}
}

// Piece combines a color and piece type.
type Piece struct {
	Color Color
	Type  PieceType
}

// IsEmpty reports whether no piece is present.
func (p Piece) IsEmpty() bool {
	return p.Type == NoPiece
}

// AssetKey returns the filename stem (e.g. "wk", "bp") matching assets/pieces/*.png.
func (p Piece) AssetKey() string {
	if p.IsEmpty() {
		return ""
	}
	c := "w"
	if p.Color == Black {
		c = "b"
	}
	switch p.Type {
	case Pawn:
		return c + "p"
	case Knight:
		return c + "n"
	case Bishop:
		return c + "b"
	case Rook:
		return c + "r"
	case Queen:
		return c + "q"
	case King:
		return c + "k"
	default:
		return ""
	}
}

// Square indexes the board from 0 (A1) to 63 (H8), rank-major (sq = rank*8 + file).
type Square uint8

const NoSquare Square = 64

// SquareFromCoords builds a square from file (0=A..7=H) and rank (0=1..7=8).
func SquareFromCoords(file, rank int) Square {
	return Square(rank*8 + file)
}

// ParseSquare parses algebraic coordinates like "e2" into a Square.
func ParseSquare(s string) (Square, error) {
	if len(s) != 2 {
		return NoSquare, fmt.Errorf("invalid square %q", s)
	}
	file := int(s[0] - 'a')
	rank := int(s[1] - '1')
	if file < 0 || file > 7 || rank < 0 || rank > 7 {
		return NoSquare, fmt.Errorf("invalid square %q", s)
	}
	return SquareFromCoords(file, rank), nil
}

// File returns 0..7 (A..H).
func (sq Square) File() int { return int(sq) % 8 }

// Rank returns 0..7 (1..8).
func (sq Square) Rank() int { return int(sq) / 8 }

// Bit returns the single-bit bitboard mask for sq.
func (sq Square) Bit() uint64 { return uint64(1) << sq }

// String formats a square in algebraic notation (e.g. "e2").
func (sq Square) String() string {
	if sq >= 64 {
		return "-"
	}
	return string([]byte{byte('a' + sq.File()), byte('1' + sq.Rank())})
}

// CastlingRights encodes castling availability in the low 4 bits.
type CastlingRights uint8

const (
	WhiteKingSide  CastlingRights = 1 << 0
	WhiteQueenSide CastlingRights = 1 << 1
	BlackKingSide  CastlingRights = 1 << 2
	BlackQueenSide CastlingRights = 1 << 3
	AllCastling                   = WhiteKingSide | WhiteQueenSide | BlackKingSide | BlackQueenSide
)

// MoveSpecial classifies special chess moves.
type MoveSpecial uint8

const (
	SpecialNormal MoveSpecial = iota
	SpecialDoublePush
	SpecialEnPassant
	SpecialCastleKing
	SpecialCastleQueen
)

// Move represents a chess move in UCI coordinates plus optional promotion and special flags.
type Move struct {
	From      Square
	To        Square
	Promotion PieceType // NoPiece if not a promotion
	Special   MoveSpecial
}

// UCI formats the move in standard UCI notation (e.g. "e2e4", "e7e8q").
func (m Move) UCI() string {
	s := m.From.String() + m.To.String()
	switch m.Promotion {
	case Queen:
		s += "q"
	case Rook:
		s += "r"
	case Bishop:
		s += "b"
	case Knight:
		s += "n"
	}
	return s
}

// ParseUCI parses a UCI move string (4 or 5 chars, e.g. "e2e4" or "e7e8q").
func ParseUCI(uci string) (Move, error) {
	if len(uci) != 4 && len(uci) != 5 {
		return Move{}, fmt.Errorf("invalid UCI move %q", uci)
	}
	from, err := ParseSquare(uci[0:2])
	if err != nil {
		return Move{}, err
	}
	to, err := ParseSquare(uci[2:4])
	if err != nil {
		return Move{}, err
	}
	promo := NoPiece
	if len(uci) == 5 {
		switch uci[4] {
		case 'q', 'Q':
			promo = Queen
		case 'r', 'R':
			promo = Rook
		case 'b', 'B':
			promo = Bishop
		case 'n', 'N':
			promo = Knight
		default:
			return Move{}, fmt.Errorf("invalid promotion piece in %q", uci)
		}
	}
	return Move{From: from, To: to, Promotion: promo}, nil
}

// GameStatus mirrors the LCD and hardware status states.
type GameStatus uint8

const (
	StatusRegular GameStatus = iota
	StatusCheck
	StatusCheckmate
	StatusStalemate
	StatusInvalid
)

func (s GameStatus) String() string {
	switch s {
	case StatusRegular:
		return "REGULAR"
	case StatusCheck:
		return "CHECK"
	case StatusCheckmate:
		return "CHECKMATE"
	case StatusStalemate:
		return "STALEMATE"
	case StatusInvalid:
		return "INVALID"
	default:
		return "UNKNOWN"
	}
}
