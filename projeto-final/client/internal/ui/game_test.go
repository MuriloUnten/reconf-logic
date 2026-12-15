package ui

import (
	"testing"

	"reconf-logic/projeto-final/client/internal/chess"
	"reconf-logic/projeto-final/client/internal/netclient"
)

func TestSquareScreenRoundTrip(t *testing.T) {
	g := &Game{}
	for sq := chess.Square(0); sq < 64; sq++ {
		x, y := g.squareToScreen(sq)
		got, ok := g.screenToSquare(x+squareSize/2, y+squareSize/2)
		if !ok || got != sq {
			t.Fatalf("sq=%s: got %s (ok=%v)", sq.String(), got.String(), ok)
		}
	}
}

func TestApplyServerMoveResponse(t *testing.T) {
	g := NewGame(nil, Config{})
	e2e4, _ := chess.ParseUCI("e2e4")
	e7e5, _ := chess.ParseUCI("e7e5")

	// Rejected move leaves board unchanged and marks StatusInvalid.
	g.applyServerMoveResponse(e2e4, netclient.MoveResponse{
		Accepted:   false,
		Status:     chess.StatusInvalid,
		ValidCount: 20,
	})
	if g.status != chess.StatusInvalid || len(g.history) != 0 {
		t.Fatalf("expected StatusInvalid and empty history, got %s, len=%d", g.status, len(g.history))
	}

	// Accepted move updates board and history.
	g.applyServerMoveResponse(e2e4, netclient.MoveResponse{
		Accepted:     true,
		Status:       chess.StatusRegular,
		ValidCount:   29,
		HasReplyMove: true,
		ReplyMove:    e7e5,
		RawMessage:   "OK e7e5 REGULAR 29",
	})
	if g.status != chess.StatusRegular || g.validCount != 29 || len(g.history) != 1 {
		t.Fatalf("unexpected state after valid move: status=%s valid=%d hist=%d", g.status, g.validCount, len(g.history))
	}
	if p := g.board.PieceAt(chess.SquareFromCoords(4, 3)); p.Type != chess.Pawn || p.Color != chess.White {
		t.Fatalf("expected white pawn on e4, got %+v", p)
	}
	if p := g.board.PieceAt(chess.SquareFromCoords(4, 4)); p.Type != chess.Pawn || p.Color != chess.Black {
		t.Fatalf("expected black pawn on e5, got %+v", p)
	}
}

func TestResolveAssetsDir(t *testing.T) {
	dir, err := ResolveAssetsDir("")
	if err != nil {
		t.Fatalf("ResolveAssetsDir failed: %v", err)
	}
	if !hasRequiredAssets(dir) {
		t.Fatalf("resolved assets dir %q missing required files", dir)
	}
}

func TestTrySubmitMoveDelegatesIllegalMoveToServer(t *testing.T) {
	g := NewGame(nil, Config{})
	from, _ := chess.ParseSquare("e2")
	to, _ := chess.ParseSquare("e5") // illegal pawn jump

	g.trySubmitMove(from, to)
	if !g.pendingRequest {
		t.Fatalf("expected illegal move to be dispatched to server/simulator instead of blocked locally")
	}
	res := <-g.results
	g.pendingRequest = false
	if res.err != nil {
		t.Fatalf("unexpected error: %v", res.err)
	}
	g.applyServerMoveResponse(res.submitted, res.resp)
	if g.status != chess.StatusInvalid {
		t.Fatalf("expected StatusInvalid from simulator, got %s", g.status)
	}
}
