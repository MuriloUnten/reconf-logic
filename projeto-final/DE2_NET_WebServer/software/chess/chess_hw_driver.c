/*
 * chess_hw_driver.c
 *
 * See chess_hw_driver.h. Register addresses mirror the ADDR_* constants in
 * ip/Chess_HW/chess_accel_avalon.vhd; CHESS_HW_0_BASE is generated into
 * system.h once the Qsys system containing a "Chess_HW_0" instance has its
 * BSP (re)generated -- see software/chess_server/README.md.
 */

#include "chess_hw_driver.h"
#include "io.h"
#include "system.h"

#define NULL 0

/* Word-addressed register map (addressUnits WORDS in Chess_HW_hw.tcl). */
#define REG_BB_WHITE_LO 0  /* .. 11 */
#define REG_BB_BLACK_LO 12 /* .. 23 */
#define REG_MOVE_STATE  24 /* 0x18 */
#define REG_CONTROL     25 /* 0x19 */
#define REG_STATUS      26 /* 0x1A */
#define REG_MOVE_COUNT  27 /* 0x1B */
#define REG_CHOSEN_MOVE 28 /* 0x1C */

#define CTRL_START       0x1
#define CTRL_SOFT_RESET  0x2
#define CTRL_MODE_BLACK  0x4

static void write_bitboards(unsigned int base_reg, const uint64_t bb[6])
{
    int i;
    for (i = 0; i < 6; i++) {
        IOWR(CHESS_HW_0_BASE, base_reg + 2 * i,     (unsigned int)(bb[i] & 0xFFFFFFFFu));
        IOWR(CHESS_HW_0_BASE, base_reg + 2 * i + 1, (unsigned int)(bb[i] >> 32));
    }
}

void chess_board_init_standard(chess_board_t *b)
{
    b->bb[0][PIECE_PAWN]   = 0x000000000000FF00ULL;
    b->bb[0][PIECE_KNIGHT] = (1ULL << 1) | (1ULL << 6);
    b->bb[0][PIECE_BISHOP] = (1ULL << 2) | (1ULL << 5);
    b->bb[0][PIECE_ROOK]   = (1ULL << 0) | (1ULL << 7);
    b->bb[0][PIECE_QUEEN]  = (1ULL << 3);
    b->bb[0][PIECE_KING]   = (1ULL << 4);

    b->bb[1][PIECE_PAWN]   = 0x00FF000000000000ULL;
    b->bb[1][PIECE_KNIGHT] = (1ULL << 57) | (1ULL << 62);
    b->bb[1][PIECE_BISHOP] = (1ULL << 58) | (1ULL << 61);
    b->bb[1][PIECE_ROOK]   = (1ULL << 56) | (1ULL << 63);
    b->bb[1][PIECE_QUEEN]  = (1ULL << 59);
    b->bb[1][PIECE_KING]   = (1ULL << 60);

    b->side_white  = 1;
    b->castling    = CASTLE_ALL;
    b->en_passant  = NO_EN_PASSANT;
}

void chess_hw_run(const chess_board_t *b, const hw_move_t *candidate, int mode_black, hw_result_t *out)
{
    unsigned int estado;
    unsigned int status;
    unsigned int packed;
    unsigned int control;
    unsigned int from_f, to_f, promo_f;

    write_bitboards(REG_BB_WHITE_LO, b->bb[0]);
    write_bitboards(REG_BB_BLACK_LO, b->bb[1]);

    if (candidate != NULL) {
        from_f  = candidate->from_sq & 0x3F;
        to_f    = candidate->to_sq & 0x3F;
        promo_f = candidate->promo & 0x7;
    } else {
        /* No candidate: pick a (from == to) pair, which can never be a
         * legal move, so VALID is guaranteed to stay 0 and the caller is
         * expected to only look at move_count/check/checkmate/stalemate. */
        from_f = 0; to_f = 0; promo_f = 0;
    }

    estado = (unsigned int)(b->castling & 0xF)
           | ((unsigned int)(b->en_passant & 0x3F) << 4)
           | (from_f << 10)
           | (to_f << 16)
           | (promo_f << 22);
    IOWR(CHESS_HW_0_BASE, REG_MOVE_STATE, estado);

    control = CTRL_START;
    if (mode_black) {
        control |= CTRL_MODE_BLACK;
    }
    IOWR(CHESS_HW_0_BASE, REG_CONTROL, control);

    do {
        status = IORD(CHESS_HW_0_BASE, REG_STATUS);
    } while ((status & 0x1u) == 0);

    out->valid      = (int)((status >> 1) & 0x1u);
    out->check      = (int)((status >> 2) & 0x1u);
    out->checkmate  = (int)((status >> 3) & 0x1u);
    out->stalemate  = (int)((status >> 4) & 0x1u);
    out->move_count = (int)IORD(CHESS_HW_0_BASE, REG_MOVE_COUNT);

    packed = IORD(CHESS_HW_0_BASE, REG_CHOSEN_MOVE);
    out->move.from_sq = (uint8_t)(packed & 0x3F);
    out->move.to_sq   = (uint8_t)((packed >> 6) & 0x3F);
    out->move.promo   = (uint8_t)((packed >> 12) & 0x7);
    out->move.special = (uint8_t)((packed >> 15) & 0x7);
}

static void clear_square(chess_board_t *b, uint8_t sq)
{
    uint64_t inv = ~(1ULL << sq);
    int c, pt;
    for (c = 0; c < 2; c++) {
        for (pt = 0; pt < 6; pt++) {
            b->bb[c][pt] &= inv;
        }
    }
}

static void revoke_castling(chess_board_t *b, uint8_t sq)
{
    switch (sq) {
    case 0:  b->castling &= (uint8_t)~CASTLE_WHITE_QUEEN; break;
    case 4:  b->castling &= (uint8_t)~(CASTLE_WHITE_KING | CASTLE_WHITE_QUEEN); break;
    case 7:  b->castling &= (uint8_t)~CASTLE_WHITE_KING; break;
    case 56: b->castling &= (uint8_t)~CASTLE_BLACK_QUEEN; break;
    case 60: b->castling &= (uint8_t)~(CASTLE_BLACK_KING | CASTLE_BLACK_QUEEN); break;
    case 63: b->castling &= (uint8_t)~CASTLE_BLACK_KING; break;
    default: break;
    }
}

void chess_board_apply_move(chess_board_t *b, const hw_move_t *m)
{
    int us = b->side_white ? 0 : 1;
    int pt = -1, placed, i;
    uint64_t from_bit = 1ULL << m->from_sq;
    uint64_t to_bit   = 1ULL << m->to_sq;

    for (i = 0; i < 6; i++) {
        if (b->bb[us][i] & from_bit) {
            pt = i;
            break;
        }
    }

    clear_square(b, m->from_sq);
    clear_square(b, m->to_sq);

    switch (m->special) {
    case SPECIAL_EN_PASSANT: {
        uint8_t cap_sq = b->side_white ? (uint8_t)(m->to_sq - 8) : (uint8_t)(m->to_sq + 8);
        clear_square(b, cap_sq);
        break;
    }
    case SPECIAL_CASTLE_KING:
        if (b->side_white) {
            b->bb[0][PIECE_ROOK] = (b->bb[0][PIECE_ROOK] & ~(1ULL << 7)) | (1ULL << 5);
        } else {
            b->bb[1][PIECE_ROOK] = (b->bb[1][PIECE_ROOK] & ~(1ULL << 63)) | (1ULL << 61);
        }
        break;
    case SPECIAL_CASTLE_QUEEN:
        if (b->side_white) {
            b->bb[0][PIECE_ROOK] = (b->bb[0][PIECE_ROOK] & ~(1ULL << 0)) | (1ULL << 3);
        } else {
            b->bb[1][PIECE_ROOK] = (b->bb[1][PIECE_ROOK] & ~(1ULL << 56)) | (1ULL << 59);
        }
        break;
    default:
        break;
    }

    placed = pt;
    if (pt == PIECE_PAWN && m->promo != NO_PROMOTION) {
        placed = m->promo;
    }
    if (placed >= 0) {
        b->bb[us][placed] |= to_bit;
    }

    if (m->special == SPECIAL_DOUBLE_PUSH) {
        b->en_passant = b->side_white ? (uint8_t)(m->from_sq + 8) : (uint8_t)(m->from_sq - 8);
    } else {
        b->en_passant = NO_EN_PASSANT;
    }

    revoke_castling(b, m->from_sq);
    revoke_castling(b, m->to_sq);

    b->side_white = !b->side_white;
}
