/*
 * lcd_display.h
 *
 * Chess-specific front panel for the DE2's 16x2 character LCD (Terasic
 * lcd_16207 Qsys component, already present in the system as
 * "lcd_16207_0" -- see software/arquivos_base/LCD.c for the original
 * generic driver this is adapted from). Formats the display exactly as
 * specified in sumario.md section 4.4:
 *
 *   Line 1: "VALID: XXX " (REG_QTD_LANCES for the position just evaluated)
 *   Line 2: REGULAR | CHECK | CHECKMATE | STALEMATE | INVALID
 */

#ifndef LCD_DISPLAY_H
#define LCD_DISPLAY_H

typedef enum {
    LCD_STATUS_REGULAR = 0,
    LCD_STATUS_CHECK,
    LCD_STATUS_CHECKMATE,
    LCD_STATUS_STALEMATE,
    LCD_STATUS_INVALID
} lcd_game_status_t;

void lcd_display_init(void);
void lcd_display_update(int valid_count, lcd_game_status_t status);
void lcd_display_idle(const char *message);

#endif /* LCD_DISPLAY_H */
