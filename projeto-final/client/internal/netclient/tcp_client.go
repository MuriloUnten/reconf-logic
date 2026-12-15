package netclient

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"

	"reconf-logic/projeto-final/client/internal/chess"
)

// TCPClient communicates with the chess server (DE2 or compatible TCP peer) over a TCP socket.
type TCPClient struct {
	mu      sync.Mutex
	addr    string
	conn    net.Conn
	reader  *bufio.Reader
	timeout time.Duration
}

// NewTCPClient dials the given host:port with the provided timeout.
func NewTCPClient(ctx context.Context, host string, port int, timeout time.Duration) (*TCPClient, error) {
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	addr := net.JoinHostPort(strings.TrimSpace(host), fmt.Sprintf("%d", port))
	dialer := net.Dialer{Timeout: timeout}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("failed to connect to %s: %w", addr, err)
	}
	return &TCPClient{
		addr:    addr,
		conn:    conn,
		reader:  bufio.NewReader(conn),
		timeout: timeout,
	}, nil
}

func (c *TCPClient) ModeName() string { return "TCP" }

func (c *TCPClient) Endpoint() string { return c.addr }

func (c *TCPClient) IsConnected() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.conn != nil
}

func (c *TCPClient) Reset(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn == nil {
		return fmt.Errorf("not connected")
	}
	if err := c.applyDeadline(ctx); err != nil {
		return err
	}
	if _, err := c.conn.Write([]byte(FormatResetCommand())); err != nil {
		return fmt.Errorf("write NEW failed: %w", err)
	}
	line, err := c.reader.ReadString('\n')
	if err != nil {
		return fmt.Errorf("read NEW ack failed: %w", err)
	}
	trimmed := strings.ToUpper(strings.TrimSpace(line))
	if !strings.HasPrefix(trimmed, "OK") {
		return fmt.Errorf("unexpected reset ack %q", strings.TrimSpace(line))
	}
	return nil
}

func (c *TCPClient) SubmitMove(ctx context.Context, _ *chess.Board, move chess.Move) (MoveResponse, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn == nil {
		return MoveResponse{}, fmt.Errorf("not connected")
	}
	if err := c.applyDeadline(ctx); err != nil {
		return MoveResponse{}, err
	}
	if _, err := c.conn.Write([]byte(FormatMoveCommand(move))); err != nil {
		return MoveResponse{}, fmt.Errorf("write MOVE failed: %w", err)
	}
	line, err := c.reader.ReadString('\n')
	if err != nil {
		return MoveResponse{}, fmt.Errorf("read server response failed: %w", err)
	}
	return ParseResponseLine(line)
}

func (c *TCPClient) applyDeadline(ctx context.Context) error {
	deadline := time.Now().Add(c.timeout)
	if ctxDeadline, ok := ctx.Deadline(); ok && ctxDeadline.Before(deadline) {
		deadline = ctxDeadline
	}
	return c.conn.SetDeadline(deadline)
}

func (c *TCPClient) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn == nil {
		return nil
	}
	err := c.conn.Close()
	c.conn = nil
	c.reader = nil
	return err
}
