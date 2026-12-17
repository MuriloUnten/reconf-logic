/*
 * main.c
 *
 * Initializes MicroC/OS-II, the DM9000A Ethernet driver and the Altera
 * NicheStack TCP/IP stack, then launches ChessServerTask once the network
 * stack is up -- the same two-phase startup used by
 * software/arquivos_base/iniche_init.c (initial task boots NicheStack,
 * waits for iniche_net_ready, then starts the application task with
 * TK_NEWTASK), minus the assignment-specific client code that file
 * accumulated from earlier lab exercises.
 */

#include <stdio.h>

/* MicroC/OS-II definitions. */
#include "includes.h"

#include "system.h"
#include "dm9000a.h"
#include "alt_error_handler.h"

/* NicheStack definitions. */
#include "ipport.h"
#include "tcpport.h"
#include "osport.h"

#include "lcd_display.h"
#include "tcp_chess_server.h"

#define INITIAL_TASK_PRIORITY 5
#define TASK_STACKSIZE         2048

static OS_STK InitialTaskStk[TASK_STACKSIZE];

/* All sockets-using tasks must be launched with TK_NEWTASK so NicheStack
 * knows about them (see the Altera NicheStack Tutorial, chapter 9). */
TK_OBJECT(to_chess_task);
TK_ENTRY(ChessServerTask);

static struct inet_taskinfo chess_task_info = {
    &to_chess_task,
    "chess tcp server",
    ChessServerTask,
    4,
    APP_STACK_SIZE,
};

static void InitialTask(void *task_data)
{
    (void)task_data;

    printf("\nChess accelerator server starting up\n");

    alt_iniche_init();
    netmain();

    /* iniche_net_ready is set once the stack has an IP address (static or
     * DHCP-assigned); the board's console (JTAG UART) prints it, per
     * readme.txt step 3-2.c. */
    while (!iniche_net_ready) {
        TK_SLEEP(1);
    }

    lcd_display_init();
    lcd_display_idle("Chess DE2 ready");

    printf("[main] NicheStack ready, starting chess TCP server on port %d\n", CHESS_SERVER_PORT);
    TK_NEWTASK(&chess_task_info);
}

int main(void)
{
    INT8U error_code;

    DM9000A_INSTANCE(DM9000A_0, dm9000a_0);
    DM9000A_INIT(DM9000A_0, dm9000a_0);

    OSTimeSet(0);

    error_code = OSTaskCreateExt(InitialTask,
                                  NULL,
                                  (void *)&InitialTaskStk[TASK_STACKSIZE - 1],
                                  INITIAL_TASK_PRIORITY,
                                  INITIAL_TASK_PRIORITY,
                                  InitialTaskStk,
                                  TASK_STACKSIZE,
                                  NULL,
                                  0);
    alt_uCOSIIErrorHandler(error_code, 0);

    OSStart();

    while (1) {
        /* Never reached: OSStart() does not return. */
    }
    return -1;
}
