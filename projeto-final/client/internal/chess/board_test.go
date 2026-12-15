package chess

import "testing"

func perft(b *Board, depth int) uint64 {
	if depth == 0 {
		return 1
	}
	moves := b.LegalMoves()
	if depth == 1 {
		return uint64(len(moves))
	}
	var nodes uint64
	for _, m := range moves {
		cp := *b
		cp.ApplyMove(m)
		nodes += perft(&cp, depth-1)
	}
	return nodes
}

func TestPerftInitialPosition(t *testing.T) {
	b := NewInitialBoard()
	expected := map[int]uint64{
		1: 20,
		2: 400,
		3: 8902,
		4: 197281,
	}
	for depth, want := range expected {
		got := perft(b, depth)
		if got != want {
			t.Fatalf("initial perft(%d) = %d, want %d", depth, got, want)
		}
	}
}

func TestPerftKiwipete(t *testing.T) {
	// Famous Kiwipete position testing castling, en passant, promotions, and pins.
	b, err := FromFEN("r3k2r/p1ppqpb1/bn2pnp1/3PN3/1p2P3/2N2Q1p/PPPBBPPP/R3K2R w KQkq - 0 1")
	if err != nil {
		t.Fatalf("FromFEN failed: %v", err)
	}
	expected := map[int]uint64{
		1: 48,
		2: 2039,
		3: 97862,
	}
	for depth, want := range expected {
		got := perft(b, depth)
		if got != want {
			t.Fatalf("kiwipete perft(%d) = %d, want %d", depth, got, want)
		}
	}
}

func TestFENRoundTrip(t *testing.T) {
	fens := []string{
		"rnbqkbnr/pppppppp/8/8/8/8/PPPPPPPP/RNBQKBNR w KQkq - 0 1",
		"r3k2r/p1ppqpb1/bn2pnp1/3PN3/1p2P3/2N2Q1p/PPPBBPPP/R3K2R w KQkq - 0 1",
		"8/2p5/3p4/KP5r/1R3p1k/8/4P1P1/8 w - - 0 1",
	}
	for _, fen := range fens {
		b, err := FromFEN(fen)
		if err != nil {
			t.Fatalf("FromFEN(%q): %v", fen, err)
		}
		if got := b.ToFEN(); got != fen {
			t.Fatalf("FEN round-trip mismatch:\n got: %s\nwant: %s", got, fen)
		}
	}
}

func TestCheckmateAndStalemateStatus(t *testing.T) {
	// Fool's mate (Black checkmates White)
	b := NewInitialBoard()
	for _, uci := range []string{"f2f3", "e7e5", "g2g4", "d8h4"} {
		m, err := ParseUCI(uci)
		if err != nil {
			t.Fatalf("ParseUCI(%s): %v", uci, err)
		}
		if _, err := b.MakeLegalMove(m); err != nil {
			t.Fatalf("MakeLegalMove(%s): %v", uci, err)
		}
	}
	status, count := b.EvaluateStatus()
	if status != StatusCheckmate || count != 0 {
		t.Fatalf("expected CHECKMATE with 0 moves, got %s (%d)", status, count)
	}

	// Classic stalemate: Black king on h8, White queen on f7, White king on g6 (Black to move)
	stale, err := FromFEN("7k/5Q2/6K1/8/8/8/8/8 b - - 0 1")
	if err != nil {
		t.Fatalf("FromFEN stalemate: %v", err)
	}
	status, count = stale.EvaluateStatus()
	if status != StatusStalemate || count != 0 {
		t.Fatalf("expected STALEMATE with 0 moves, got %s (%d)", status, count)
	}
}

func TestEnPassantAndPromotion(t *testing.T) {
	b, err := FromFEN("4k3/3P4/8/4pP2/8/8/8/4K3 w - e6 0 1")
	if err != nil {
		t.Fatalf("FromFEN: %v", err)
	}
	// En passant f5e6
	ep, _ := ParseUCI("f5e6")
	resolved, err := b.MakeLegalMove(ep)
	if err != nil {
		t.Fatalf("en passant failed: %v", err)
	}
	if resolved.Special != SpecialEnPassant {
		t.Fatalf("expected SpecialEnPassant, got %v", resolved.Special)
	}
	if !b.PieceAt(SquareFromCoords(4, 4)).IsEmpty() { // e5 should be empty
		t.Fatalf("captured en passant pawn still present on e5")
	}

	// Black king move (f7 is attacked by the white pawn on e6, so move to e7)
	bk, _ := ParseUCI("e8e7")
	if _, err := b.MakeLegalMove(bk); err != nil {
		t.Fatalf("black king move failed: %v", err)
	}

	// White pawn promotion d7d8n
	promo, _ := ParseUCI("d7d8n")
	if _, err := b.MakeLegalMove(promo); err != nil {
		t.Fatalf("promotion failed: %v", err)
	}
	p := b.PieceAt(SquareFromCoords(3, 7))
	if p.Color != White || p.Type != Knight {
		t.Fatalf("expected white knight on d8, got %+v", p)
	}
}
