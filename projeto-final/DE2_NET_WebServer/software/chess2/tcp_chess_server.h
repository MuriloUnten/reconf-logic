/*
 * tcp_chess_server.h
 *
 * TCP socket server and game-turn state machine. Implements the wire
 * protocol expected by the Go client
 * (client/internal/netclient/protocol.go, cross-checked against the
 * behaviour of LocalSimulator in local_sim.go):
 *
 *   Client -> Server:
 *     "NEW\n"            start a new game (board reset to the standard
 *                        starting position, White to move)
 *     "MOVE <uci>\n"     submit White's move in UCI form (e.g. "e2e4",
 *                        "e7e8q")
 *
 *   Server -> Client (always exactly one line, newline-terminated):
 *     "OK\n"                                       (NEW acknowledgement)
 *     "INVALID <white_legal_count>\n"               rejected candidate move
 *     "END <CHECKMATE|STALEMATE> 0\n"                White's move ended the
 *                                                    game immediately (Black
 *                                                    has no legal reply)
 *     "OK <reply_uci> <status> <white_next_count>\n" White's move was
 *                                                    applied, Black replied
 *                                                    with <reply_uci>;
 *                                                    <status> describes the
 *                                                    position White now
 *                                                    faces (REGULAR, CHECK,
 *                                                    CHECKMATE or STALEMATE)
 *
 * All chess-rule logic (legality, check/checkmate/stalemate detection and
 * Black's random reply selection) runs on the Chess_HW accelerator via
 * chess_hw_driver.c; this module only holds the current board bitboards,
 * forwards client requests to hardware, mechanically applies the moves
 * hardware resolves, and formats responses.
 */

#ifndef TCP_CHESS_SERVER_H
#define TCP_CHESS_SERVER_H

#define CHESS_SERVER_PORT 2000

/* Entry point for the Nios II / uC/OS-II task (registered with NicheStack
 * via TK_NEWTASK in main.c). Never returns. */
void ChessServerTask(void *task_data);

#endif /* TCP_CHESS_SERVER_H */
