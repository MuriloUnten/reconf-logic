/*
 * chess_hw_driver.h
 *
 * Driver for the Chess_HW Avalon-MM accelerator (ip/Chess_HW,
 * chess_accel_avalon.vhd). Encodings (piece types, move-special values,
 * castling-rights bits) are kept identical to client/internal/chess on the
 * Go client, so that a move read back from hardware can be written straight
 * onto the wire as UCI text, and a move parsed from UCI can be written
 * straight into hardware registers.
 */

#ifndef CHESS_HW_DRIVER_H
#define CHESS_HW_DRIVER_H

#include <stdint.h>

/* Piece-type indices (matches client/internal/chess.PieceType and the
 * bitboard ordering expected by BB_BRANCAS/BB_PRETAS). */
#define PIECE_PAWN   0
#define PIECE_KNIGHT 1
#define PIECE_BISHOP 2
#define PIECE_ROOK   3
#define PIECE_QUEEN  4
#define PIECE_KING   5

#define NO_PROMOTION 0 /* reuses the unused PIECE_PAWN value */

/* Move.Special encoding (matches client/internal/chess.MoveSpecial). */
#define SPECIAL_NORMAL        0
#define SPECIAL_DOUBLE_PUSH   1
#define SPECIAL_EN_PASSANT    2
#define SPECIAL_CASTLE_KING   3
#define SPECIAL_CASTLE_QUEEN  4

/* Castling-rights bits within REG_ESTADO_LANCE[3:0]. */
#define CASTLE_WHITE_KING  0x1
#define CASTLE_WHITE_QUEEN 0x2
#define CASTLE_BLACK_KING  0x4
#define CASTLE_BLACK_QUEEN 0x8
#define CASTLE_ALL (CASTLE_WHITE_KING | CASTLE_WHITE_QUEEN | CASTLE_BLACK_KING | CASTLE_BLACK_QUEEN)

/* Sentinel meaning "no en passant target square"; square A1 (index 0) can
 * never genuinely be one, since a pawn can never rest on rank 1/8 without
 * promoting (see chess_pkg.vhd / generate_targets() for the hardware side of
 * this argument). */
#define NO_EN_PASSANT 0

typedef struct {
    uint64_t bb[2][6];  /* bb[color][piece type]; color 0 = White, 1 = Black */
    int      side_white; /* 1 = White to move */
    uint8_t  castling;    /* 4-bit castling rights, CASTLE_* bits */
    uint8_t  en_passant;  /* target square, or NO_EN_PASSANT */
} chess_board_t;

typedef struct {
    uint8_t from_sq;
    uint8_t to_sq;
    uint8_t promo;   /* NO_PROMOTION or PIECE_KNIGHT..PIECE_QUEEN */
    uint8_t special; /* SPECIAL_* */
} hw_move_t;

typedef struct {
    int       valid;      /* candidate move (mode_black=0 only) was legal */
    int       check;      /* side whose moves were scanned is in check */
    int       checkmate;
    int       stalemate;
    int       move_count; /* legal-move count for the position scanned */
    hw_move_t move;       /* validated White move, or Black's chosen reply */
} hw_result_t;

/* Fills 'b' with the standard chess starting position, White to move, full
 * castling rights, no en passant target. */
void chess_board_init_standard(chess_board_t *b);

/* Runs the hardware accelerator once (uploads the position, writes
 * REG_CONTROLE, busy-polls REG_STATUS.DONE) and fills 'out'.
 *
 *   mode_black = 0: generate/validate White's moves against 'candidate'
 *                   (pass NULL to only obtain move_count/check/checkmate/
 *                   stalemate for the current position, e.g. to compute the
 *                   status of White's upcoming turn after Black has moved).
 *   mode_black = 1: generate Black's moves and have the hardware LFSR pick
 *                   one at random; 'candidate' is ignored.
 */
void chess_hw_run(const chess_board_t *b, const hw_move_t *candidate, int mode_black, hw_result_t *out);

/* Mechanically applies a hardware-resolved move to the board (no legality
 * checking is performed here -- 'm' must already come from a chess_hw_run()
 * call with 'valid' or a nonzero move_count). */
void chess_board_apply_move(chess_board_t *b, const hw_move_t *m);

#endif /* CHESS_HW_DRIVER_H */
