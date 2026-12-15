--------------------------------------------------------------------------------
-- lfsr_selector.vhd
--
-- Free-running maximal-length Fibonacci LFSR used as the pseudo-random
-- source for selecting Black's reply move (REG_CONTROLE.MODO = '1').
--
-- The register free-runs on every system clock cycle regardless of what the
-- rest of the accelerator is doing. Because the number of clock cycles the
-- move-generation FSM takes to finish a position is itself a function of the
-- board content (how many pieces, how many candidate squares), sampling this
-- counter at the moment the scan completes (chess_accel_avalon.vhd, state
-- ST_FINISH) yields a value that is unpredictable from the Nios II
-- software's point of view, which is all that is required here: picking one
-- of the legal moves uniformly enough for a casual opponent, not
-- cryptographic randomness.
--------------------------------------------------------------------------------

library IEEE;
use IEEE.STD_LOGIC_1164.ALL;

entity lfsr_selector is
    generic (
        WIDTH : integer := 8
    );
    port (
        clk   : in  std_logic;
        reset : in  std_logic;
        value : out std_logic_vector(WIDTH - 1 downto 0)
    );
end entity lfsr_selector;

architecture rtl of lfsr_selector is
    -- Must never be seeded with all zeros (that is the LFSR's dead state).
    signal reg      : std_logic_vector(WIDTH - 1 downto 0) := (0 => '1', others => '0');
    signal feedback : std_logic;
begin
    -- 8-bit maximal-length polynomial x^8 + x^6 + x^5 + x^4 + 1.
    feedback <= reg(7) xor reg(5) xor reg(4) xor reg(3);

    process (clk, reset)
    begin
        if reset = '1' then
            reg <= (0 => '1', others => '0');
        elsif rising_edge(clk) then
            reg <= reg(WIDTH - 2 downto 0) & feedback;
        end if;
    end process;

    value <= reg;
end architecture rtl;
