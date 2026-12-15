# Go Chess Client (Final Project - Reconfigurable Logic)

Graphical chess client application written in **Go** (using [Ebitengine](https://ebitengine.org/)) for playing as White against the Altera DE2 board over TCP sockets, using the board and piece sprites in `../assets/`.

## Operating Modes

1. **Local Sim (`offline-lfsr`)**:
   - Default mode when launched without arguments.
   - Simulates the DE2 server locally (move validation, `VALID: XXX` legal move count, `CHECK` / `CHECKMATE` / `STALEMATE` / `INVALID` status detection, and pseudo-random legal Black replies) so the interface and rules can be tested without hardware.
2. **TCP**:
   - Connects to the TCP server configured by IP and Port (via the UI or command-line arguments).
   - Move legality validation is always delegated to the server/DE2 (so illegal moves submitted on the board are sent to the FPGA to verify `INVALID` detection).

## Running

From the `client/` directory:

```powershell
# Launch in Local Sim mode (can switch to TCP in the UI at any time)
go run .

# Or launch and connect immediately over TCP
go run . 192.168.1.100 5000

# Or using explicit flags
go run . -tcp -host 192.168.1.100 -port 5000
```

To compile a standalone Windows executable:

```powershell
go build -o chess-client.exe .
```

## Provisional TCP Protocol (`internal/netclient/protocol.go`)

Commands sent by the client (newline-terminated `\n`):
- `NEW\n` — resets the game on the server (expects a line starting with `OK`).
- `MOVE <uci>\n` — submits White's move (e.g. `MOVE e2e4\n`, `MOVE e7e8q\n`).

Supported server responses (newline-terminated `\n`):
- `OK <black_uci> <REGULAR|CHECK|CHECKMATE|STALEMATE> <valid_count>\n`
- `END <CHECKMATE|STALEMATE> <valid_count>\n` (when White's move ends the game)
- `INVALID [valid_count]\n` (when White's move is rejected)

If the final DE2 server protocol changes (for instance, to a binary packet mapped directly to VHDL registers), only `internal/netclient/protocol.go` needs to be updated.
