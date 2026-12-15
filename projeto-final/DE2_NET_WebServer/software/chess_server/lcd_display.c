/*
 * lcd_display.c
 *
 * See lcd_display.h. Register layout (same 16207 controller as
 * software/arquivos_base/LCD.c): offset 0 = write command, offset 2 = write
 * data character.
 */

#include <string.h>
#include <unistd.h>
#include "io.h"
#include "system.h"
#include "lcd_display.h"

#define LCD_CMD(data)  IOWR(LCD_16207_0_BASE, 0, (data))
#define LCD_DATA(data) IOWR(LCD_16207_0_BASE, 2, (data))

static void lcd_delay(void)
{
    usleep(2000);
}

static void lcd_write_string(const char *text)
{
    while (*text != '\0') {
        LCD_DATA((unsigned char)*text);
        lcd_delay();
        text++;
    }
}

void lcd_display_init(void)
{
    LCD_CMD(0x38); lcd_delay(); /* 8-bit, 2-line, 5x8 font */
    LCD_CMD(0x0C); lcd_delay(); /* display on, cursor off */
    LCD_CMD(0x01); lcd_delay(); /* clear display */
    LCD_CMD(0x06); lcd_delay(); /* increment cursor, no shift */
    LCD_CMD(0x80); lcd_delay(); /* home, line 1 */
}

static const char *status_text(lcd_game_status_t status)
{
    switch (status) {
    case LCD_STATUS_CHECK:     return "CHECK   ";
    case LCD_STATUS_CHECKMATE: return "CHECKMATE";
    case LCD_STATUS_STALEMATE: return "STALEMATE";
    case LCD_STATUS_INVALID:   return "INVALID ";
    case LCD_STATUS_REGULAR:
    default:                   return "REGULAR ";
    }
}

void lcd_display_update(int valid_count, lcd_game_status_t status)
{
    char line1[17];
    int n;

    if (valid_count < 0) {
        valid_count = 0;
    }
    if (valid_count > 999) {
        valid_count = 999;
    }

    /* "VALID: XXX " -- manual formatting avoids depending on a
     * sprintf()/newlib-nano configuration that may not include it. */
    strcpy(line1, "VALID: ");
    n = 7;
    if (valid_count >= 100) {
        line1[n++] = (char)('0' + (valid_count / 100) % 10);
    }
    if (valid_count >= 10) {
        line1[n++] = (char)('0' + (valid_count / 10) % 10);
    }
    line1[n++] = (char)('0' + valid_count % 10);
    line1[n++] = ' ';
    line1[n] = '\0';

    LCD_CMD(0x01); lcd_delay(); /* clear */
    LCD_CMD(0x80); lcd_delay(); /* line 1 */
    lcd_write_string(line1);
    LCD_CMD(0xC0); lcd_delay(); /* line 2 */
    lcd_write_string(status_text(status));
}

void lcd_display_idle(const char *message)
{
    LCD_CMD(0x01); lcd_delay();
    LCD_CMD(0x80); lcd_delay();
    lcd_write_string(message);
}
