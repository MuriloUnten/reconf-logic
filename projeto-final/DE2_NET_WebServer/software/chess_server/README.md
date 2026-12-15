# Chess DE2 server (Nios II / uC/OS-II / NicheStack)

This directory holds the plain C sources for the Nios II application that
pairs with `ip/Chess_HW` (the VHDL accelerator) and the Go client in
`client/`. It is **not** an Eclipse project by itself (no `.cproject` /
`.project`): those are tool-generated and specific to the exact BSP they were
created against, so they must be created on a machine with the Nios II
Software Build Tools for Eclipse (bundled with Quartus II 13.0sp1), against
the BSP generated from *your* updated Qsys system.

## Files

| File | Purpose |
| --- | --- |
| `main.c` | uC/OS-II + NicheStack bring-up, starts `ChessServerTask`. |
| `tcp_chess_server.c/.h` | TCP protocol + per-turn game flow (see header for the wire protocol, matches `client/internal/netclient/protocol.go`). |
| `chess_hw_driver.c/.h` | Register-level driver for the `Chess_HW` Avalon-MM accelerator. |
| `lcd_display.c/.h` | 16x2 LCD formatting (`VALID: XXX` / game status), per sumario.md 4.4. |
| `dm9000a.c/.h`, `dm9000a_regs.h` | Ethernet driver, copied unmodified from `software/arquivos_base`. |
| `network_utilities.c/.h`, `network_config.h` | NicheStack MAC/IP address callbacks, copied from `software/arquivos_base` (the static IP fallback constants were split into `network_config.h` so this project does not need the original tutorial's unrelated LED/telnet-menu header). |
| `alt_error_handler.c/.h`, `basic_io.h` | Generic error handling / IO macros, copied unmodified from `software/arquivos_base`. |
| `SSS_DE2_115.c/.h` | DE2-specific MAC-from-flash helper, copied unmodified from `software/arquivos_base`. |

## Creating the Eclipse project (on a machine with Quartus/Nios II EDS)

1. In Qsys, add the `Chess_HW` component (see `ip/Chess_HW/Chess_HW_hw.tcl`
   for the exact steps) and regenerate the system; recompile the Quartus
   project and program the DE2 (see the top-level
   `IMPLEMENTACAO_DE2.md` for the full list of Qsys changes).
2. Nios II SBT for Eclipse: *File > New > Nios II Application and BSP from
   Template*, select the compiled `.sopcinfo`, template "Blank Project".
3. In the generated BSP's *System Library Properties*:
   - Operating System: `Micrium MicroC/OS-II`.
   - Set `OS_TASK_STAT_EN`/stack sizes as needed; keep defaults otherwise.
   - Under *Connectivity*, enable the NicheStack TCP/IP Stack - Nios II
     Edition (`ALT_INICHE`), with the DM9000A driver.
   - Enable `enum_type_old` / `ipport.h` settings as described in the
     Altera NicheStack Tutorial / `Nios II Software Developer's Handbook`,
     chapter 9, "Ethernet & the TCP/IP Stack" (this is the same BSP
     configuration the removed `software/a2` and `software/AES` Eclipse
     projects used, before repository cleanup removed their compiled
     `.cproject`/BSP along with the rest of those two unrelated,
     already-finished assignments).
4. Add all the `.c` files in this directory to the new application project
   (copy them in, or add this folder as a linked source folder) and build.
5. `Run As > Nios II Hardware` with the DE2 connected; the JTAG UART console
   prints the DHCP/static IP address once NicheStack is ready, per
   `readme.txt` step 3-2.c.

## Notes

- All chess rule logic (legality, check/checkmate/stalemate, Black's random
  reply) runs on `Chess_HW`; this code only uploads/downloads registers and
  does bookkeeping (`chess_board_apply_move`) on the already-validated move
  hardware returns. It never re-derives legality in C.
- `game_board` is a single global, single-game-at-a-time state (one TCP
  client at a time, matching `listen(fd_listen, 1)`), consistent with the
  project's one-human-vs-one-board scope.
- Not yet exercised with the real hardware or with ModelSim on this machine
  (no Quartus/Nios II EDS available during development here) -- validate the
  accelerator's move counts against a few known FEN positions and/or
  `client`'s local simulator before trusting it in a live game. See
  `IMPLEMENTACAO_DE2.md` at the project root for suggested checks.
