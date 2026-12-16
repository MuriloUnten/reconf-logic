package ui

import (
	"context"
	"fmt"
	"image/color"
	"strconv"
	"strings"
	"time"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"

	"reconf-logic/projeto-final/client/internal/chess"
	"reconf-logic/projeto-final/client/internal/netclient"
)

const (
	ScreenWidth  = 980
	ScreenHeight = 680

	boardX     float32 = 36
	boardY     float32 = 32
	boardSize  float32 = 600
	squareSize float32 = boardSize / 8

	panelX float32 = 660
	panelW float32 = 296
)

// Config controls startup mode and connection defaults.
type Config struct {
	Host       string
	Port       int
	StartInTCP bool
	AssetsDir  string
}

type asyncKind int

const (
	kindConnect asyncKind = iota
	kindMove
	kindReset
)

type asyncResult struct {
	kind      asyncKind
	submitted chess.Move
	resp      netclient.MoveResponse
	tcpClient *netclient.TCPClient
	err       error
}

type moveLogEntry struct {
	Number int
	White  string
	Black  string
}

// Game implements ebiten.Game for the chess client UI (local user plays White).
type Game struct {
	assets *Assets

	board       *chess.Board
	status      chess.GameStatus
	validCount  int
	hasLastMove bool
	lastFrom    chess.Square
	lastTo      chess.Square

	// Pointer / drag state
	selectedSq  chess.Square
	legalFrom   []chess.Move
	dragging    bool
	dragSq      chess.Square
	dragPosX    float32
	dragPosY    float32
	pressStartX float32
	pressStartY float32

	// Promotion picker state
	promoActive bool
	promoFrom   chess.Square
	promoTo     chess.Square

	// Networking / simulator
	tcpMode        bool
	client         netclient.ChessServerClient
	pendingRequest bool
	results        chan asyncResult
	hostField      textField
	portField      textField

	// Feedback & history
	history   []moveLogEntry
	statusLog string
}

// NewGame initializes the chess client state and optionally kicks off a TCP connection.
func NewGame(assets *Assets, cfg Config) *Game {
	if cfg.Host == "" {
		cfg.Host = "192.168.1.100"
	}
	if cfg.Port <= 0 {
		cfg.Port = 5000
	}

	g := &Game{
		assets:     assets,
		board:      chess.NewInitialBoard(),
		status:     chess.StatusRegular,
		validCount: 20,
		selectedSq: chess.NoSquare,
		dragSq:     chess.NoSquare,
		tcpMode:    cfg.StartInTCP,
		results:    make(chan asyncResult, 8),
		hostField: textField{
			label:  "IP",
			value:  cfg.Host,
			maxLen: 45,
		},
		portField: textField{
			label:  "Port",
			value:  strconv.Itoa(cfg.Port),
			maxLen: 5,
			digits: true,
		},
	}

	if cfg.StartInTCP {
		g.statusLog = fmt.Sprintf("Connecting to %s:%d...", cfg.Host, cfg.Port)
		g.startConnect()
	} else {
		g.client = netclient.NewLocalSimulator(uint64(time.Now().UnixNano()))
		g.statusLog = "Local Simulator mode active (simulated LFSR)."
	}
	return g
}

func (g *Game) Layout(_, _ int) (int, int) {
	return ScreenWidth, ScreenHeight
}

func (g *Game) Update() error {
	g.pollAsyncResults()

	mxInt, myInt := ebiten.CursorPosition()
	mx, my := float32(mxInt), float32(myInt)
	justPressed := inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft)
	justReleased := inpututil.IsMouseButtonJustReleased(ebiten.MouseButtonLeft)

	// Text inputs only active when in TCP mode and not currently connected/pending.
	canEditEndpoint := g.tcpMode && !g.isTCPConnected() && !g.pendingRequest
	if canEditEndpoint {
		g.hostField.handleInput(g.hostRect(), mx, my, justPressed)
		g.portField.handleInput(g.portRect(), mx, my, justPressed)
	} else if justPressed {
		g.hostField.focused = false
		g.portField.focused = false
	}

	if justPressed {
		if g.handlePanelClick(mx, my) {
			return nil
		}
	}

	if g.promoActive {
		if inpututil.IsKeyJustPressed(ebiten.KeyEscape) {
			g.promoActive = false
			g.clearSelection()
		} else if justPressed {
			g.handlePromotionClick(mx, my)
		}
		return nil
	}

	g.handleBoardPointer(mx, my, justPressed, justReleased)
	return nil
}

func (g *Game) pollAsyncResults() {
	for {
		select {
		case res := <-g.results:
			g.pendingRequest = false
			switch res.kind {
			case kindConnect:
				if res.err != nil {
					g.statusLog = truncateText("TCP error: "+res.err.Error(), 46)
					continue
				}
				if g.client != nil {
					_ = g.client.Close()
				}
				g.client = res.tcpClient
				g.resetLocalBoard()
				g.statusLog = "Connected to " + res.tcpClient.Endpoint()

			case kindReset:
				if res.err != nil {
					g.statusLog = truncateText("Reset error: "+res.err.Error(), 46)
					continue
				}
				g.resetLocalBoard()
				g.statusLog = "New game started."

			case kindMove:
				if res.err != nil {
					g.statusLog = truncateText("Network error: "+res.err.Error(), 46)
					continue
				}
				g.applyServerMoveResponse(res.submitted, res.resp)
			}
		default:
			return
		}
	}
}

func (g *Game) applyServerMoveResponse(submitted chess.Move, resp netclient.MoveResponse) {
	if !resp.Accepted {
		g.status = chess.StatusInvalid
		if resp.ValidCount >= 0 {
			g.validCount = resp.ValidCount
		}
		g.statusLog = "Move rejected by server: " + submitted.UCI()
		return
	}

	// Apply White's accepted move on the local board.
	if _, err := g.board.MakeLegalMove(submitted); err != nil {
		// If server accepted a move while local validation was off, apply directly.
		g.board.ApplyMove(submitted)
	}
	g.hasLastMove = true
	g.lastFrom = submitted.From
	g.lastTo = submitted.To

	entry := moveLogEntry{
		Number: len(g.history) + 1,
		White:  submitted.UCI(),
	}

	if resp.HasReplyMove {
		if _, err := g.board.MakeLegalMove(resp.ReplyMove); err != nil {
			g.board.ApplyMove(resp.ReplyMove)
		}
		g.lastFrom = resp.ReplyMove.From
		g.lastTo = resp.ReplyMove.To
		entry.Black = resp.ReplyMove.UCI()
	}
	g.history = append(g.history, entry)

	localStatus, localCount := g.board.EvaluateStatus()
	g.status = resp.Status
	if resp.ValidCount >= 0 {
		g.validCount = resp.ValidCount
	} else {
		g.validCount = localCount
	}
	if resp.RawMessage != "" {
		g.statusLog = truncateText(resp.RawMessage, 46)
	} else {
		g.status = localStatus
		g.statusLog = fmt.Sprintf("%s | VALID: %03d", g.status.String(), g.validCount)
	}
}

func (g *Game) handlePanelClick(mx, my float32) bool {
	if g.simModeRect().contains(mx, my) && !g.pendingRequest {
		if g.tcpMode {
			g.switchToSimulator()
		}
		return true
	}
	if g.tcpModeRect().contains(mx, my) && !g.pendingRequest {
		if !g.tcpMode {
			g.switchToTCPMode()
		}
		return true
	}
	if g.tcpMode && g.connectBtnRect().contains(mx, my) && !g.pendingRequest {
		if g.isTCPConnected() {
			_ = g.client.Close()
			g.client = nil
			g.statusLog = "Disconnected from server."
		} else {
			g.startConnect()
		}
		return true
	}
	if g.newGameBtnRect().contains(mx, my) && !g.pendingRequest {
		g.triggerReset()
		return true
	}
	return false
}

func (g *Game) switchToSimulator() {
	if g.client != nil {
		_ = g.client.Close()
	}
	g.tcpMode = false
	g.client = netclient.NewLocalSimulator(uint64(time.Now().UnixNano()))
	g.resetLocalBoard()
	g.statusLog = "Local Simulator mode active."
}

func (g *Game) switchToTCPMode() {
	if g.client != nil {
		_ = g.client.Close()
	}
	g.tcpMode = true
	g.client = nil
	g.resetLocalBoard()
	g.statusLog = "TCP mode selected. Click Connect."
}

func (g *Game) startConnect() {
	host := strings.TrimSpace(g.hostField.value)
	port, err := strconv.Atoi(strings.TrimSpace(g.portField.value))
	if host == "" || err != nil || port <= 0 || port > 65535 {
		g.statusLog = "Invalid IP or port."
		return
	}
	g.pendingRequest = true
	g.statusLog = fmt.Sprintf("Connecting to %s:%d...", host, port)

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		c, dialErr := netclient.NewTCPClient(ctx, host, port, 5*time.Second)
		if dialErr == nil {
			// The server keeps its game state across TCP connections (it only
			// resets on an explicit "NEW"), so without this the local board
			// here could start fresh while the server is still mid- or
			// post- a previous game -- every subsequent move would then be
			// judged against a position the UI never shows.
			if resetErr := c.Reset(ctx); resetErr != nil {
				_ = c.Close()
				g.results <- asyncResult{kind: kindConnect, err: fmt.Errorf("connected but failed to sync new game: %w", resetErr)}
				return
			}
		}
		g.results <- asyncResult{kind: kindConnect, tcpClient: c, err: dialErr}
	}()
}

func (g *Game) triggerReset() {
	if g.client == nil || !g.client.IsConnected() {
		g.resetLocalBoard()
		g.statusLog = "Board reset locally."
		return
	}
	g.pendingRequest = true
	client := g.client
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		err := client.Reset(ctx)
		g.results <- asyncResult{kind: kindReset, err: err}
	}()
}

func (g *Game) resetLocalBoard() {
	g.board = chess.NewInitialBoard()
	g.status = chess.StatusRegular
	g.validCount = 20
	g.hasLastMove = false
	g.promoActive = false
	g.history = nil
	g.clearSelection()
}

func (g *Game) canInteractBoard() bool {
	if g.pendingRequest || g.promoActive {
		return false
	}
	if g.status == chess.StatusCheckmate || g.status == chess.StatusStalemate {
		return false
	}
	if g.board.SideToMove != chess.White {
		return false
	}
	if g.tcpMode && !g.isTCPConnected() {
		return false
	}
	return g.client != nil
}

func (g *Game) handleBoardPointer(mx, my float32, justPressed, justReleased bool) {
	if !g.canInteractBoard() {
		g.dragging = false
		return
	}

	if justPressed {
		sq, ok := g.screenToSquare(mx, my)
		if !ok {
			g.clearSelection()
			return
		}
		piece := g.board.PieceAt(sq)
		if g.selectedSq != chess.NoSquare {
			if sq == g.selectedSq {
				g.startDrag(sq, mx, my)
				return
			}
			if !piece.IsEmpty() && piece.Color == chess.White {
				g.selectSquare(sq)
				g.startDrag(sq, mx, my)
				return
			}
			// Attempt move from selectedSq -> sq
			g.trySubmitMove(g.selectedSq, sq)
			g.clearSelection()
			return
		}

		if !piece.IsEmpty() && piece.Color == chess.White {
			g.selectSquare(sq)
			g.startDrag(sq, mx, my)
		}
	}

	if g.dragging {
		g.dragPosX = mx
		g.dragPosY = my
		if justReleased {
			g.dragging = false
			dx := mx - g.pressStartX
			dy := my - g.pressStartY
			// Treat tiny movement on the same square as a click-to-select, not a drop.
			if dx*dx+dy*dy < 25 {
				return
			}
			if target, ok := g.screenToSquare(mx, my); ok && target != g.dragSq {
				g.trySubmitMove(g.dragSq, target)
				g.clearSelection()
			}
		}
	}
}

func (g *Game) selectSquare(sq chess.Square) {
	g.selectedSq = sq
	g.legalFrom = g.board.LegalMovesFrom(sq)
}

func (g *Game) startDrag(sq chess.Square, mx, my float32) {
	g.dragging = true
	g.dragSq = sq
	g.dragPosX = mx
	g.dragPosY = my
	g.pressStartX = mx
	g.pressStartY = my
}

func (g *Game) clearSelection() {
	g.selectedSq = chess.NoSquare
	g.legalFrom = nil
	g.dragging = false
	g.dragSq = chess.NoSquare
}

func (g *Game) trySubmitMove(from, to chess.Square) {
	moving := g.board.PieceAt(from)
	if moving.Color == chess.White && moving.Type == chess.Pawn && to.Rank() == 7 {
		g.promoActive = true
		g.promoFrom = from
		g.promoTo = to
		return
	}
	// Always delegate legality validation to the DE2 server (or local simulator).
	g.dispatchMove(chess.Move{From: from, To: to, Promotion: chess.NoPiece})
}

func (g *Game) dispatchMove(mv chess.Move) {
	if g.client == nil || !g.client.IsConnected() {
		g.statusLog = "No active server connection."
		return
	}
	g.pendingRequest = true
	g.statusLog = "Sending " + mv.UCI() + "..."
	boardSnap := g.board.Clone()
	client := g.client

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		resp, err := client.SubmitMove(ctx, boardSnap, mv)
		g.results <- asyncResult{
			kind:      kindMove,
			submitted: mv,
			resp:      resp,
			err:       err,
		}
	}()
}

func (g *Game) handlePromotionClick(mx, my float32) {
	choices := [4]chess.PieceType{chess.Queen, chess.Rook, chess.Bishop, chess.Knight}
	rects := promoOptionRects()
	for i, r := range rects {
		if r.contains(mx, my) {
			mv := chess.Move{
				From:      g.promoFrom,
				To:        g.promoTo,
				Promotion: choices[i],
			}
			g.promoActive = false
			g.clearSelection()
			g.dispatchMove(mv)
			return
		}
	}
	// Clicking outside cancels promotion selection.
	if !promoBoxRect().contains(mx, my) {
		g.promoActive = false
		g.clearSelection()
	}
}

func (g *Game) isTCPConnected() bool {
	return g.tcpMode && g.client != nil && g.client.IsConnected()
}

func (g *Game) Draw(screen *ebiten.Image) {
	screen.Fill(color.RGBA{0x12, 0x16, 0x1c, 0xff})

	g.drawBoard(screen)
	g.drawSidePanel(screen)
	if g.promoActive {
		g.drawPromotionModal(screen)
	}
}

func (g *Game) drawBoard(screen *ebiten.Image) {
	// Outer frame
	vector.FillRect(screen, boardX-4, boardY-4, boardSize+8, boardSize+8, color.RGBA{0x2b, 0x33, 0x3e, 0xff}, false)

	// Base board asset (8_bit.png)
	op := &ebiten.DrawImageOptions{}
	bw, bh := g.assets.Board.Bounds().Dx(), g.assets.Board.Bounds().Dy()
	op.GeoM.Scale(float64(boardSize)/float64(bw), float64(boardSize)/float64(bh))
	op.GeoM.Translate(float64(boardX), float64(boardY))
	op.Filter = ebiten.FilterLinear
	screen.DrawImage(g.assets.Board, op)

	// Last move highlight
	if g.hasLastMove {
		g.highlightSquare(screen, g.lastFrom, color.RGBA{0xf6, 0xc3, 0x43, 0x55})
		g.highlightSquare(screen, g.lastTo, color.RGBA{0xf6, 0xc3, 0x43, 0x6e})
	}

	// King-in-check highlight
	if g.status == chess.StatusCheck || g.status == chess.StatusCheckmate {
		kbb := g.board.BB[g.board.SideToMove][chess.King]
		for sq := chess.Square(0); sq < 64; sq++ {
			if kbb&sq.Bit() != 0 {
				g.highlightSquare(screen, sq, color.RGBA{0xe5, 0x39, 0x35, 0x88})
			}
		}
	}

	// Selected square highlight
	if g.selectedSq != chess.NoSquare {
		g.highlightSquare(screen, g.selectedSq, color.RGBA{0x58, 0xa6, 0xff, 0x66})
		x, y := g.squareToScreen(g.selectedSq)
		vector.StrokeRect(screen, x+1, y+1, squareSize-2, squareSize-2, 2.5, color.RGBA{0x58, 0xa6, 0xff, 0xee}, false)
	}

	// Legal move hints (always shown)
	if g.selectedSq != chess.NoSquare {
		seen := make(map[chess.Square]bool, len(g.legalFrom))
		for _, m := range g.legalFrom {
			if seen[m.To] {
				continue
			}
			seen[m.To] = true
			x, y := g.squareToScreen(m.To)
			cx, cy := x+squareSize/2, y+squareSize/2
			if !g.board.PieceAt(m.To).IsEmpty() || m.Special == chess.SpecialEnPassant {
				vector.StrokeCircle(screen, cx, cy, squareSize*0.42, 4, color.RGBA{0x18, 0x1c, 0x22, 0x77}, true)
			} else {
				vector.FillCircle(screen, cx, cy, squareSize*0.16, color.RGBA{0x18, 0x1c, 0x22, 0x77}, true)
			}
		}
	}

	// Drag hover target outline
	if g.dragging {
		if hoverSq, ok := g.screenToSquare(g.dragPosX, g.dragPosY); ok {
			hx, hy := g.squareToScreen(hoverSq)
			vector.StrokeRect(screen, hx+2, hy+2, squareSize-4, squareSize-4, 2, color.RGBA{0xff, 0xff, 0xff, 0xaa}, false)
		}
	}

	// Draw static pieces
	for sq := chess.Square(0); sq < 64; sq++ {
		if g.dragging && sq == g.dragSq {
			continue
		}
		p := g.board.PieceAt(sq)
		if p.IsEmpty() {
			continue
		}
		x, y := g.squareToScreen(sq)
		g.drawPieceSprite(screen, p, x, y, squareSize)
	}

	// Draw dragged piece on top
	if g.dragging && g.dragSq != chess.NoSquare {
		p := g.board.PieceAt(g.dragSq)
		if !p.IsEmpty() {
			size := squareSize * 1.08
			g.drawPieceSprite(screen, p, g.dragPosX-size/2, g.dragPosY-size/2, size)
		}
	}

	// Board coordinates (ranks 8..1 and files a..h, White at bottom)
	coordClr := color.RGBA{0x8b, 0x94, 0x9e, 0xff}
	for i := 0; i < 8; i++ {
		rankLabel := strconv.Itoa(8 - i)
		fileLabel := string(byte('a' + i))
		drawText(screen, g.assets.FontBold, 13, rankLabel, boardX-16, boardY+float32(i)*squareSize+squareSize/2, coordClr, text.AlignCenter, text.AlignCenter)
		drawText(screen, g.assets.FontBold, 13, fileLabel, boardX+float32(i)*squareSize+squareSize/2, boardY+boardSize+18, coordClr, text.AlignCenter, text.AlignCenter)
	}
}

func (g *Game) drawPieceSprite(screen *ebiten.Image, p chess.Piece, x, y, cellSize float32) {
	sprite := g.assets.Pieces[p.AssetKey()]
	if sprite == nil {
		return
	}
	target := cellSize * 0.84
	offset := (cellSize - target) / 2
	pw, ph := sprite.Bounds().Dx(), sprite.Bounds().Dy()
	op := &ebiten.DrawImageOptions{}
	op.GeoM.Scale(float64(target)/float64(pw), float64(target)/float64(ph))
	op.GeoM.Translate(float64(x+offset), float64(y+offset))
	op.Filter = ebiten.FilterLinear
	screen.DrawImage(sprite, op)
}

func (g *Game) highlightSquare(screen *ebiten.Image, sq chess.Square, clr color.Color) {
	x, y := g.squareToScreen(sq)
	vector.FillRect(screen, x, y, squareSize, squareSize, clr, false)
}

func (g *Game) drawSidePanel(screen *ebiten.Image) {
	mxInt, myInt := ebiten.CursorPosition()
	mx, my := float32(mxInt), float32(myInt)

	// Header
	drawText(screen, g.assets.FontBold, 20, "DE2 Chess Client", panelX, 28, color.RGBA{0xf0, 0xf6, 0xfc, 0xff}, text.AlignStart, text.AlignStart)
	
	// LCD-style Status Banner
	statusCard := rect{panelX, 78, panelW, 50}
	vector.FillRect(screen, statusCard.x, statusCard.y, statusCard.w, statusCard.h, color.RGBA{0x18, 0x1e, 0x26, 0xff}, false)
	vector.StrokeRect(screen, statusCard.x, statusCard.y, statusCard.w, statusCard.h, 1.5, color.RGBA{0x30, 0x36, 0x3d, 0xff}, false)

	badgeClr := statusBadgeColor(g.status)
	badge := rect{statusCard.x + 12, statusCard.y + 12, 126, 26}
	vector.FillRect(screen, badge.x, badge.y, badge.w, badge.h, badgeClr, false)
	drawText(screen, g.assets.FontBold, 13, g.status.String(), badge.x+badge.w/2, badge.y+badge.h/2, color.RGBA{0x0d, 0x11, 0x17, 0xff}, text.AlignCenter, text.AlignCenter)

	validText := fmt.Sprintf("VALID: %03d", max(0, g.validCount))
	drawText(screen, g.assets.FontMono, 15, validText, statusCard.x+statusCard.w-12, statusCard.y+25, color.RGBA{0x7e, 0xe7, 0x87, 0xff}, text.AlignEnd, text.AlignCenter)

	// Connection & Mode Card
	connCard := rect{panelX, 140, panelW, 198}
	vector.FillRect(screen, connCard.x, connCard.y, connCard.w, connCard.h, color.RGBA{0x18, 0x1e, 0x26, 0xff}, false)
	vector.StrokeRect(screen, connCard.x, connCard.y, connCard.w, connCard.h, 1.5, color.RGBA{0x30, 0x36, 0x3d, 0xff}, false)

	drawText(screen, g.assets.FontBold, 13, "Connection / Mode", connCard.x+12, connCard.y+12, color.RGBA{0xe6, 0xed, 0xf3, 0xff}, text.AlignStart, text.AlignStart)

	btnBg := color.RGBA{0x21, 0x26, 0x2d, 0xff}
	btnHover := color.RGBA{0x2d, 0x35, 0x40, 0xff}
	btnFg := color.RGBA{0xe6, 0xed, 0xf3, 0xff}

	simR := g.simModeRect()
	tcpR := g.tcpModeRect()
	drawButton(screen, simR, "Local Sim", g.assets, btnBg, btnHover, btnFg, !g.tcpMode, simR.contains(mx, my), g.pendingRequest)
	drawButton(screen, tcpR, "TCP", g.assets, btnBg, btnHover, btnFg, g.tcpMode, tcpR.contains(mx, my), g.pendingRequest)

	drawText(screen, g.assets.FontRegular, 11, "Server IP", g.hostRect().x, g.hostRect().y-14, color.RGBA{0x8b, 0x94, 0x9e, 0xff}, text.AlignStart, text.AlignStart)
	drawText(screen, g.assets.FontRegular, 11, "Port", g.portRect().x, g.portRect().y-14, color.RGBA{0x8b, 0x94, 0x9e, 0xff}, text.AlignStart, text.AlignStart)

	canEdit := g.tcpMode && !g.isTCPConnected() && !g.pendingRequest
	g.hostField.draw(screen, g.hostRect(), g.assets, canEdit)
	g.portField.draw(screen, g.portRect(), g.assets, canEdit)

	connBtn := g.connectBtnRect()
	connLabel := "Connect TCP"
	connBg := color.RGBA{0x1f, 0x6f, 0xeb, 0xff}
	connHover := color.RGBA{0x38, 0x8b, 0xfd, 0xff}
	if g.isTCPConnected() {
		connLabel = "Disconnect"
		connBg = color.RGBA{0xb6, 0x23, 0x24, 0xff}
		connHover = color.RGBA{0xd7, 0x3a, 0x49, 0xff}
	}
	drawButton(screen, connBtn, connLabel, g.assets, connBg, connHover, btnFg, false, connBtn.contains(mx, my), !g.tcpMode || g.pendingRequest)

	// Connection indicator row cleanly positioned below the Connect button
	dotClr := color.RGBA{0x3f, 0xb9, 0x50, 0xff}
	connState := "Simulator ready"
	if g.tcpMode {
		if g.isTCPConnected() {
			connState = "Connected: " + g.client.Endpoint()
		} else {
			dotClr = color.RGBA{0xf8, 0x51, 0x49, 0xff}
			connState = "Disconnected"
		}
	}
	statusRowY := connCard.y + 179
	vector.FillCircle(screen, connCard.x+18, statusRowY, 5, dotClr, true)
	drawText(screen, g.assets.FontRegular, 12, truncateText(connState, 34), connCard.x+30, statusRowY, color.RGBA{0x8b, 0x94, 0x9e, 0xff}, text.AlignStart, text.AlignCenter)

	// Game Controls Card
	ctrlCard := rect{panelX, 348, panelW, 52}
	vector.FillRect(screen, ctrlCard.x, ctrlCard.y, ctrlCard.w, ctrlCard.h, color.RGBA{0x18, 0x1e, 0x26, 0xff}, false)
	vector.StrokeRect(screen, ctrlCard.x, ctrlCard.y, ctrlCard.w, ctrlCard.h, 1.5, color.RGBA{0x30, 0x36, 0x3d, 0xff}, false)

	newR := g.newGameBtnRect()
	drawButton(screen, newR, "New Game", g.assets, btnBg, btnHover, btnFg, false, newR.contains(mx, my), g.pendingRequest)

	// Move History Card
	histCard := rect{panelX, 412, panelW, 220}
	vector.FillRect(screen, histCard.x, histCard.y, histCard.w, histCard.h, color.RGBA{0x18, 0x1e, 0x26, 0xff}, false)
	vector.StrokeRect(screen, histCard.x, histCard.y, histCard.w, histCard.h, 1.5, color.RGBA{0x30, 0x36, 0x3d, 0xff}, false)

	drawText(screen, g.assets.FontBold, 13, "Move History", histCard.x+12, histCard.y+10, color.RGBA{0xe6, 0xed, 0xf3, 0xff}, text.AlignStart, text.AlignStart)

	startIdx := 0
	if len(g.history) > 9 {
		startIdx = len(g.history) - 9
	}
	if len(g.history) == 0 {
		drawText(screen, g.assets.FontRegular, 12, "No moves played yet.", histCard.x+12, histCard.y+38, color.RGBA{0x6e, 0x76, 0x81, 0xff}, text.AlignStart, text.AlignStart)
	} else {
		for idx, item := range g.history[startIdx:] {
			line := fmt.Sprintf("%2d. %-6s %s", item.Number, item.White, item.Black)
			drawText(screen, g.assets.FontMono, 12, line, histCard.x+12, histCard.y+36+float32(idx)*18, color.RGBA{0xc9, 0xd1, 0xd9, 0xff}, text.AlignStart, text.AlignStart)
		}
	}

	// Footer log bar
	drawText(screen, g.assets.FontMono, 11, g.statusLog, panelX, 644, color.RGBA{0x79, 0xc0, 0xff, 0xff}, text.AlignStart, text.AlignStart)
}

func (g *Game) drawPromotionModal(screen *ebiten.Image) {
	// Dim board
	vector.FillRect(screen, boardX, boardY, boardSize, boardSize, color.RGBA{0x00, 0x00, 0x00, 0x99}, false)

	box := promoBoxRect()
	vector.FillRect(screen, box.x, box.y, box.w, box.h, color.RGBA{0x1c, 0x22, 0x2b, 0xff}, false)
	vector.StrokeRect(screen, box.x, box.y, box.w, box.h, 2, color.RGBA{0x58, 0xa6, 0xff, 0xff}, false)

	drawText(screen, g.assets.FontBold, 15, "Choose promotion", box.x+box.w/2, box.y+22, color.RGBA{0xf0, 0xf6, 0xfc, 0xff}, text.AlignCenter, text.AlignCenter)

	mxInt, myInt := ebiten.CursorPosition()
	mx, my := float32(mxInt), float32(myInt)
	choices := [4]chess.PieceType{chess.Queen, chess.Rook, chess.Bishop, chess.Knight}
	for i, r := range promoOptionRects() {
		bg := color.RGBA{0x28, 0x30, 0x3b, 0xff}
		if r.contains(mx, my) {
			bg = color.RGBA{0x38, 0x45, 0x56, 0xff}
		}
		vector.FillRect(screen, r.x, r.y, r.w, r.h, bg, false)
		vector.StrokeRect(screen, r.x, r.y, r.w, r.h, 1.5, color.RGBA{0x48, 0x54, 0x64, 0xff}, false)
		g.drawPieceSprite(screen, chess.Piece{Color: chess.White, Type: choices[i]}, r.x, r.y, r.w)
	}
}

func promoBoxRect() rect {
	w, h := float32(340), float32(130)
	return rect{
		x: boardX + (boardSize-w)/2,
		y: boardY + (boardSize-h)/2,
		w: w,
		h: h,
	}
}

func promoOptionRects() [4]rect {
	box := promoBoxRect()
	var rects [4]rect
	size := float32(68)
	gap := float32(12)
	startX := box.x + (box.w-(4*size+3*gap))/2
	y := box.y + 44
	for i := 0; i < 4; i++ {
		rects[i] = rect{startX + float32(i)*(size+gap), y, size, size}
	}
	return rects
}

func statusBadgeColor(s chess.GameStatus) color.Color {
	switch s {
	case chess.StatusRegular:
		return color.RGBA{0x3f, 0xb9, 0x50, 0xff}
	case chess.StatusCheck:
		return color.RGBA{0xd2, 0x99, 0x22, 0xff}
	case chess.StatusCheckmate:
		return color.RGBA{0xf8, 0x51, 0x49, 0xff}
	case chess.StatusStalemate:
		return color.RGBA{0x8b, 0x94, 0x9e, 0xff}
	case chess.StatusInvalid:
		return color.RGBA{0xf8, 0x51, 0x49, 0xff}
	default:
		return color.RGBA{0x58, 0xa6, 0xff, 0xff}
	}
}

func (g *Game) simModeRect() rect    { return rect{panelX + 12, 174, 132, 30} }
func (g *Game) tcpModeRect() rect    { return rect{panelX + 152, 174, 132, 30} }
func (g *Game) hostRect() rect       { return rect{panelX + 12, 228, 184, 30} }
func (g *Game) portRect() rect       { return rect{panelX + 204, 228, 80, 30} }
func (g *Game) connectBtnRect() rect { return rect{panelX + 12, 268, panelW - 24, 32} }
func (g *Game) newGameBtnRect() rect { return rect{panelX + 12, 358, panelW - 24, 32} }

func (g *Game) squareToScreen(sq chess.Square) (float32, float32) {
	col := sq.File()
	row := 7 - sq.Rank()
	return boardX + float32(col)*squareSize, boardY + float32(row)*squareSize
}

func (g *Game) screenToSquare(mx, my float32) (chess.Square, bool) {
	if mx < boardX || mx >= boardX+boardSize || my < boardY || my >= boardY+boardSize {
		return chess.NoSquare, false
	}
	col := int((mx - boardX) / squareSize)
	row := int((my - boardY) / squareSize)
	if col < 0 || col > 7 || row < 0 || row > 7 {
		return chess.NoSquare, false
	}
	file := col
	rank := 7 - row
	return chess.SquareFromCoords(file, rank), true
}
