package netclient

import (
	"context"
	"fmt"
	"math/rand/v2"
	"sync"

	"reconf-logic/projeto-final/client/internal/chess"
)

// LocalSimulator emulates the DE2 chess server locally so the GUI and protocol
// flow can be tested end-to-end without hardware.
type LocalSimulator struct {
	mu    sync.Mutex
	board *chess.Board
	rng   *rand.Rand
}

// NewLocalSimulator creates a local pseudo-random chess opponent.
func NewLocalSimulator(seed uint64) *LocalSimulator {
	return &LocalSimulator{
		board: chess.NewInitialBoard(),
		rng:   rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15)),
	}
}

func (s *LocalSimulator) ModeName() string  { return "Local Sim" }
func (s *LocalSimulator) Endpoint() string  { return "offline-lfsr" }
func (s *LocalSimulator) IsConnected() bool { return true }

func (s *LocalSimulator) Reset(_ context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.board = chess.NewInitialBoard()
	return nil
}

func (s *LocalSimulator) SubmitMove(_ context.Context, _ *chess.Board, move chess.Move) (MoveResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.board.SideToMove != chess.White {
		return MoveResponse{
			Accepted:   false,
			Status:     chess.StatusInvalid,
			ValidCount: 0,
			RawMessage: "INVALID (not white turn)",
		}, nil
	}

	if _, err := s.board.MakeLegalMove(move); err != nil {
		_, whiteCount := s.board.EvaluateStatus()
		return MoveResponse{
			Accepted:   false,
			Status:     chess.StatusInvalid,
			ValidCount: whiteCount,
			RawMessage: fmt.Sprintf("INVALID %d", whiteCount),
		}, nil
	}

	statusAfterWhite, blackCount := s.board.EvaluateStatus()
	if blackCount == 0 {
		return MoveResponse{
			Accepted:     true,
			Status:       statusAfterWhite,
			ValidCount:   0,
			HasReplyMove: false,
			RawMessage:   fmt.Sprintf("END %s 0", statusAfterWhite.String()),
		}, nil
	}

	legalBlack := s.board.LegalMoves()
	chosen := legalBlack[s.rng.IntN(len(legalBlack))]
	s.board.ApplyMove(chosen)

	statusAfterBlack, whiteNextCount := s.board.EvaluateStatus()
	return MoveResponse{
		Accepted:     true,
		Status:       statusAfterBlack,
		ValidCount:   whiteNextCount,
		HasReplyMove: true,
		ReplyMove:    chosen,
		RawMessage:   fmt.Sprintf("OK %s %s %d", chosen.UCI(), statusAfterBlack.String(), whiteNextCount),
	}, nil
}

func (s *LocalSimulator) Close() error { return nil }
