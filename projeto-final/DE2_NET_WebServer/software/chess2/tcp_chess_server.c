/*
 * tcp_chess_server.c
 *
 * See tcp_chess_server.h for the protocol description. This task owns the
 * single persistent game_board (the Chess_HW accelerator itself is
 * stateless: every call re-uploads the full position), and drives the LCD
 * with the position's legal-move count / status on every turn, as specified
 * in sumario.md section 4.4.
 */

#include <stdio.h>
#include <string.h>

/* MicroC/OS-II + NicheStack definitions (same headers used throughout
 * software/arquivos_base). */
#include "includes.h"
#include "ipport.h"
#include "tcpport.h"

#include "alt_error_handler.h"
#include "chess_hw_driver.h"
#include "lcd_display.h"
#include "tcp_chess_server.h"

#define LINE_BUF_SIZE 32

static chess_board_t game_board;
static int           game_active;

static void send_line(int fd, const char *s)
{
    send(fd, (void *)s, strlen(s), 0);
}

/* Parses "e2", "a7", etc. into a 0..63 square index. Returns 0 on success. */
static int parse_square(const char *s, uint8_t *out)
{
    if (s[0] < 'a' || s[0] > 'h' || s[1] < '1' || s[1] > '8') {
        return -1;
    }
    *out = (uint8_t)((s[1] - '1') * 8 + (s[0] - 'a'));
    return 0;
}

/* Parses a 4 or 5 character UCI move ("e2e4", "e7e8q", ...). Returns 0 on
 * success. 'special' is always SPECIAL_NORMAL here: the real special-move
 * classification (double push / en passant / castling) is resolved by
 * hardware and read back in hw_result_t.move, never guessed in software. */
static int parse_uci(const char *uci, hw_move_t *out)
{
    size_t len = strlen(uci);
    if (len != 4 && len != 5) {
        return -1;
    }
    if (parse_square(uci, &out->from_sq) != 0) {
        return -1;
    }
    if (parse_square(uci + 2, &out->to_sq) != 0) {
        return -1;
    }
    out->promo   = NO_PROMOTION;
    out->special = SPECIAL_NORMAL;
    if (len == 5) {
        switch (uci[4]) {
        case 'q': case 'Q': out->promo = PIECE_QUEEN;  break;
        case 'r': case 'R': out->promo = PIECE_ROOK;   break;
        case 'b': case 'B': out->promo = PIECE_BISHOP; break;
        case 'n': case 'N': out->promo = PIECE_KNIGHT; break;
        default: return -1;
        }
    }
    return 0;
}

static void move_to_uci(const hw_move_t *m, char *buf)
{
    buf[0] = (char)('a' + (m->from_sq % 8));
    buf[1] = (char)('1' + (m->from_sq / 8));
    buf[2] = (char)('a' + (m->to_sq % 8));
    buf[3] = (char)('1' + (m->to_sq / 8));
    buf[4] = '\0';
    switch (m->promo) {
    case PIECE_QUEEN:  buf[4] = 'q'; buf[5] = '\0'; break;
    case PIECE_ROOK:   buf[4] = 'r'; buf[5] = '\0'; break;
    case PIECE_BISHOP: buf[4] = 'b'; buf[5] = '\0'; break;
    case PIECE_KNIGHT: buf[4] = 'n'; buf[5] = '\0'; break;
    default: break;
    }
}

/* Derives the textual/LCD status from a hw_result_t, matching
 * GameStatus.String() in client/internal/chess/types.go. */
static const char *status_name(const hw_result_t *r, lcd_game_status_t *lcd_status)
{
    if (r->move_count == 0) {
        if (r->checkmate) { *lcd_status = LCD_STATUS_CHECKMATE; return "CHECKMATE"; }
        *lcd_status = LCD_STATUS_STALEMATE;
        return "STALEMATE";
    }
    if (r->check) {
        *lcd_status = LCD_STATUS_CHECK;
        return "CHECK";
    }
    *lcd_status = LCD_STATUS_REGULAR;
    return "REGULAR";
}

/* Resets game_board/game_active to a fresh standard position and refreshes
 * the LCD accordingly, without writing anything to a socket. Shared by the
 * "NEW" command and by ChessServerTask's accept loop: the server's game
 * state is static and survives across TCP connections, so a client that
 * connects without sending "NEW" first (e.g. after a previous session ended
 * or was dropped mid-game) must not have its moves judged against whatever
 * position that earlier session left behind. */
static void reset_game_state(void)
{
    hw_result_t  opening;
    lcd_game_status_t lcd_status;

    chess_board_init_standard(&game_board);
    game_active = 1;

    /* Query hardware for White's legal-move count in the starting position
     * (20, by the rules of chess) instead of hardcoding it, so the LCD
     * always reflects what the accelerator actually computed. */
    chess_hw_run(&game_board, NULL, 0, &opening);
    status_name(&opening, &lcd_status);
    lcd_display_update(opening.move_count, lcd_status);
}

static void handle_move(int fd, const char *uci)
{
    hw_move_t   candidate;
    hw_result_t white_result, black_result, next_result;
    char        response[48];
    char        reply_uci[8];
    lcd_game_status_t lcd_status;
    const char *status_str;

    if (!game_active) {
        send_line(fd, "INVALID\n");
        return;
    }

    if (parse_uci(uci, &candidate) != 0) {
        send_line(fd, "INVALID\n");
        return;
    }

    /* 1) Validate White's candidate move against the current position, and
     *    (whether valid or not) learn White's legal-move count there. */
    chess_hw_run(&game_board, &candidate, 0, &white_result);

    if (!white_result.valid) {
        sprintf(response, "INVALID %d\n", white_result.move_count);
        send_line(fd, response);
        lcd_display_update(white_result.move_count, LCD_STATUS_INVALID);
        return;
    }

    chess_board_apply_move(&game_board, &white_result.move);

    /* 2) Generate Black's legal replies for the resulting position and have
     *    hardware pick one at random. move_count/check here describe
     *    Black's situation right after White's move. */
    chess_hw_run(&game_board, NULL, 1, &black_result);

    if (black_result.move_count == 0) {
        lcd_status = black_result.checkmate ? LCD_STATUS_CHECKMATE : LCD_STATUS_STALEMATE;
        sprintf(response, "END %s 0\n", black_result.checkmate ? "CHECKMATE" : "STALEMATE");
        send_line(fd, response);
        lcd_display_update(0, lcd_status);
        game_active = 0;
        return;
    }

    chess_board_apply_move(&game_board, &black_result.move);
    move_to_uci(&black_result.move, reply_uci);

    /* 3) Learn the status of the position White now faces (no particular
     *    candidate is being validated here, hence the NULL). */
    chess_hw_run(&game_board, NULL, 0, &next_result);
    status_str = status_name(&next_result, &lcd_status);

    sprintf(response, "OK %s %s %d\n", reply_uci, status_str, next_result.move_count);
    send_line(fd, response);
    lcd_display_update(next_result.move_count, lcd_status);

    if (next_result.checkmate || next_result.stalemate) {
        game_active = 0;
    }
}

static void handle_command(int fd, char *line)
{
    if (strncmp(line, "NEW", 3) == 0) {
        reset_game_state();
        send_line(fd, "OK\n");
    } else if (strncmp(line, "MOVE ", 5) == 0) {
        handle_move(fd, line + 5);
    } else {
        send_line(fd, "ERR unknown command\n");
    }
}

void ChessServerTask(void *task_data)
{
    int fd_listen, fd_client;
    struct sockaddr_in addr;
    struct sockaddr_in incoming_addr;
    int addr_len;
    char line_buf[LINE_BUF_SIZE];
    int  line_len;

    (void)task_data;

    chess_board_init_standard(&game_board);
    game_active = 1;

    if ((fd_listen = socket(AF_INET, SOCK_STREAM, 0)) < 0) {
        alt_NetworkErrorHandler(EXPANDED_DIAGNOSIS_CODE, "[chess_server] socket() failed");
    }

    memset(&addr, 0, sizeof(addr));
    addr.sin_family      = AF_INET;
    addr.sin_port        = htons(CHESS_SERVER_PORT);
    addr.sin_addr.s_addr = INADDR_ANY;

    if (bind(fd_listen, (struct sockaddr *)&addr, sizeof(addr)) < 0) {
        alt_NetworkErrorHandler(EXPANDED_DIAGNOSIS_CODE, "[chess_server] bind() failed");
    }
    if (listen(fd_listen, 1) < 0) {
        alt_NetworkErrorHandler(EXPANDED_DIAGNOSIS_CODE, "[chess_server] listen() failed");
    }

    printf("[chess_server] listening on TCP port %d\n", CHESS_SERVER_PORT);
    lcd_display_idle("Chess DE2 ready");

    for (;;) {
        addr_len = sizeof(incoming_addr);
        fd_client = accept(fd_listen, (struct sockaddr *)&incoming_addr, &addr_len);
        if (fd_client < 0) {
            continue;
        }
        printf("[chess_server] client connected from %s\n", inet_ntoa(incoming_addr.sin_addr));
        reset_game_state();

        line_len = 0;
        for (;;) {
            int n = recv(fd_client, &line_buf[line_len], 1, 0);
            if (n <= 0) {
                break; /* connection closed or error */
            }
            if (line_buf[line_len] == '\n') {
                line_buf[line_len] = '\0';
                if (line_len > 0 && line_buf[line_len - 1] == '\r') {
                    line_buf[line_len - 1] = '\0';
                }
                handle_command(fd_client, line_buf);
                line_len = 0;
            } else {
                line_len++;
                if (line_len >= LINE_BUF_SIZE - 1) {
                    line_len = 0; /* overlong line: discard and resync */
                }
            }
        }

        printf("[chess_server] client disconnected\n");
        close(fd_client);
        lcd_display_idle("Chess DE2 ready");
    }
}
