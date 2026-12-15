package netclient

import (
	"bufio"
	"context"
	"net"
	"strings"
	"testing"
	"time"

	"reconf-logic/projeto-final/client/internal/chess"
)

func TestParseResponseLine(t *testing.T) {
	cases := []struct {
		line         string
		wantAccepted bool
		wantStatus   chess.GameStatus
		wantCount    int
		wantReply    string
		wantHasReply bool
	}{
		{"OK e7e5 REGULAR 20\n", true, chess.StatusRegular, 20, "e7e5", true},
		{"OK d8h4 CHECK 3\n", true, chess.StatusCheck, 3, "d8h4", true},
		{"OK - CHECKMATE 0\n", true, chess.StatusCheckmate, 0, "", false},
		{"END STALEMATE 0\n", true, chess.StatusStalemate, 0, "", false},
		{"INVALID 20\n", false, chess.StatusInvalid, 20, "", false},
		{"INVALID\n", false, chess.StatusInvalid, -1, "", false},
	}

	for _, tc := range cases {
		got, err := ParseResponseLine(tc.line)
		if err != nil {
			t.Fatalf("ParseResponseLine(%q): %v", tc.line, err)
		}
		if got.Accepted != tc.wantAccepted || got.Status != tc.wantStatus || got.ValidCount != tc.wantCount || got.HasReplyMove != tc.wantHasReply {
			t.Fatalf("ParseResponseLine(%q) = %+v", tc.line, got)
		}
		if tc.wantHasReply && got.ReplyMove.UCI() != tc.wantReply {
			t.Fatalf("reply = %s, want %s", got.ReplyMove.UCI(), tc.wantReply)
		}
	}
}

func TestTCPClientRoundTrip(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	defer ln.Close()

	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		r := bufio.NewReader(conn)
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			line = strings.TrimSpace(line)
			switch line {
			case "NEW":
				_, _ = conn.Write([]byte("OK NEW\n"))
			case "MOVE e2e4":
				_, _ = conn.Write([]byte("OK e7e5 REGULAR 29\n"))
			case "MOVE e2e5":
				_, _ = conn.Write([]byte("INVALID 29\n"))
			}
		}
	}()

	tcpAddr := ln.Addr().(*net.TCPAddr)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	client, err := NewTCPClient(ctx, "127.0.0.1", tcpAddr.Port, 2*time.Second)
	if err != nil {
		t.Fatalf("NewTCPClient: %v", err)
	}
	defer client.Close()

	if err := client.Reset(ctx); err != nil {
		t.Fatalf("Reset: %v", err)
	}

	m1, _ := chess.ParseUCI("e2e4")
	resp, err := client.SubmitMove(ctx, nil, m1)
	if err != nil {
		t.Fatalf("SubmitMove e2e4: %v", err)
	}
	if !resp.Accepted || !resp.HasReplyMove || resp.ReplyMove.UCI() != "e7e5" || resp.ValidCount != 29 {
		t.Fatalf("unexpected response: %+v", resp)
	}

	m2, _ := chess.ParseUCI("e2e5")
	resp2, err := client.SubmitMove(ctx, nil, m2)
	if err != nil {
		t.Fatalf("SubmitMove e2e5: %v", err)
	}
	if resp2.Accepted || resp2.Status != chess.StatusInvalid {
		t.Fatalf("expected INVALID rejection, got %+v", resp2)
	}
}

func TestLocalSimulator(t *testing.T) {
	sim := NewLocalSimulator(42)
	ctx := context.Background()

	bad, _ := chess.ParseUCI("e2e5")
	respBad, err := sim.SubmitMove(ctx, nil, bad)
	if err != nil {
		t.Fatalf("SubmitMove bad: %v", err)
	}
	if respBad.Accepted || respBad.Status != chess.StatusInvalid || respBad.ValidCount != 20 {
		t.Fatalf("unexpected bad response: %+v", respBad)
	}

	good, _ := chess.ParseUCI("e2e4")
	respGood, err := sim.SubmitMove(ctx, nil, good)
	if err != nil {
		t.Fatalf("SubmitMove good: %v", err)
	}
	if !respGood.Accepted || !respGood.HasReplyMove || respGood.ValidCount <= 0 {
		t.Fatalf("unexpected good response: %+v", respGood)
	}
}
