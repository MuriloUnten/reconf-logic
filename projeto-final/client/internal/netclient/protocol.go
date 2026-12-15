package netclient

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"reconf-logic/projeto-final/client/internal/chess"
)

// MoveResponse represents the server evaluation of a submitted White move
// and the optional Black reply move.
type MoveResponse struct {
	Accepted     bool
	Status       chess.GameStatus
	ValidCount   int // -1 if not provided by server
	HasReplyMove bool
	ReplyMove    chess.Move
	RawMessage   string
}

// ChessServerClient abstracts communication with either the DE2 TCP server
// or the built-in local simulator.
type ChessServerClient interface {
	ModeName() string
	Endpoint() string
	IsConnected() bool
	Reset(ctx context.Context) error
	SubmitMove(ctx context.Context, board *chess.Board, move chess.Move) (MoveResponse, error)
	Close() error
}

// FormatMoveCommand encodes a move for the TCP wire protocol.
// Isolated here so protocol adjustments only affect protocol.go.
func FormatMoveCommand(m chess.Move) string {
	return fmt.Sprintf("MOVE %s\n", m.UCI())
}

// FormatResetCommand encodes a new-game reset command.
func FormatResetCommand() string {
	return "NEW\n"
}

// ParseResponseLine decodes a server response line.
// Supported forms:
//   - "INVALID" or "INVALID <valid_count>" or "ERR ..."
//   - "END <CHECKMATE|STALEMATE> [valid_count]"
//   - "OK <reply_uci|-> [REGULAR|CHECK|CHECKMATE|STALEMATE] [valid_count]"
func ParseResponseLine(line string) (MoveResponse, error) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return MoveResponse{}, fmt.Errorf("empty server response")
	}

	fields := strings.Fields(trimmed)
	cmd := strings.ToUpper(fields[0])

	switch cmd {
	case "INVALID", "ERR":
		validCount := -1
		if len(fields) >= 2 {
			if n, err := strconv.Atoi(fields[1]); err == nil {
				validCount = n
			}
		}
		return MoveResponse{
			Accepted:   false,
			Status:     chess.StatusInvalid,
			ValidCount: validCount,
			RawMessage: trimmed,
		}, nil

	case "END":
		if len(fields) < 2 {
			return MoveResponse{}, fmt.Errorf("malformed END response %q", trimmed)
		}
		status, err := parseStatus(fields[1])
		if err != nil {
			return MoveResponse{}, err
		}
		validCount := 0
		if len(fields) >= 3 {
			if n, err := strconv.Atoi(fields[2]); err == nil {
				validCount = n
			}
		}
		return MoveResponse{
			Accepted:     true,
			Status:       status,
			ValidCount:   validCount,
			HasReplyMove: false,
			RawMessage:   trimmed,
		}, nil

	case "OK":
		if len(fields) == 1 {
			return MoveResponse{Accepted: true, Status: chess.StatusRegular, ValidCount: -1, RawMessage: trimmed}, nil
		}
		resp := MoveResponse{
			Accepted:   true,
			Status:     chess.StatusRegular,
			ValidCount: -1,
			RawMessage: trimmed,
		}
		replyToken := fields[1]
		if replyToken != "-" && strings.ToUpper(replyToken) != "NONE" {
			mv, err := chess.ParseUCI(replyToken)
			if err != nil {
				return MoveResponse{}, fmt.Errorf("invalid reply move in %q: %w", trimmed, err)
			}
			resp.HasReplyMove = true
			resp.ReplyMove = mv
		}
		if len(fields) >= 3 {
			status, err := parseStatus(fields[2])
			if err != nil {
				return MoveResponse{}, err
			}
			resp.Status = status
		}
		if len(fields) >= 4 {
			n, err := strconv.Atoi(fields[3])
			if err != nil {
				return MoveResponse{}, fmt.Errorf("invalid valid count in %q: %w", trimmed, err)
			}
			resp.ValidCount = n
		}
		return resp, nil

	default:
		return MoveResponse{}, fmt.Errorf("unknown server response %q", trimmed)
	}
}

func parseStatus(token string) (chess.GameStatus, error) {
	switch strings.ToUpper(strings.TrimSpace(token)) {
	case "REGULAR", "OK":
		return chess.StatusRegular, nil
	case "CHECK":
		return chess.StatusCheck, nil
	case "CHECKMATE":
		return chess.StatusCheckmate, nil
	case "STALEMATE":
		return chess.StatusStalemate, nil
	case "INVALID":
		return chess.StatusInvalid, nil
	default:
		return chess.StatusRegular, fmt.Errorf("unknown game status %q", token)
	}
}
