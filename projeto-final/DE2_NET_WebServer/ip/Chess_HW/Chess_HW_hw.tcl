# Qsys/SOPC Builder component descriptor for the chess move-generation
# accelerator, modeled on ip/User_HW/User_HW_hw.tcl (the single-byte register
# file it replaces) but widened to the 32-bit / 5-bit-word-address register
# map described in sumario.md and chess_accel_avalon.vhd.
#
# To import this component on a machine with Quartus/Qsys installed:
#   1. Open the project's Qsys system (system_0.qsys) in Qsys/Platform
#      Designer.
#   2. Remove the existing "User_HW_0" instance (it is superseded by this
#      component).
#   3. File > New Component..., point it at this .tcl file (or use
#      "IP Catalog > Add content" with ip/Chess_HW as the search path), then
#      add "Chess_HW" to the system as "Chess_HW_0".
#   4. Connect Chess_HW_0's clock/reset to the system clock/reset, connect
#      its avalon_slave_0 to the Nios II data master, and assign it a base
#      address (32 words / 0x80 bytes of address space).
#   5. Regenerate HDL (Generate > Generate HDL...) and recompile the Quartus
#      project.
#   6. Regenerate the Nios II BSP so that system.h exposes CHESS_HW_0_BASE.

package require -exact qsys 13.1

set_module_property DESCRIPTION "Bitboard chess move-generation/validation accelerator"
set_module_property NAME Chess_HW
set_module_property VERSION 1.0
set_module_property INTERNAL false
set_module_property OPAQUE_ADDRESS_MAP true
set_module_property AUTHOR "Projeto Final - Logica Reconfiguravel"
set_module_property DISPLAY_NAME Chess_HW
set_module_property INSTANTIATE_IN_SYSTEM_MODULE true
set_module_property EDITABLE true
set_module_property ANALYZE_HDL AUTO
set_module_property REPORT_TO_TALKBACK false
set_module_property ALLOW_GREYBOX_GENERATION false

#
# file sets
#
add_fileset QUARTUS_SYNTH QUARTUS_SYNTH "" ""
set_fileset_property QUARTUS_SYNTH TOP_LEVEL Chess_HW
set_fileset_property QUARTUS_SYNTH ENABLE_RELATIVE_INCLUDE_PATHS false
add_fileset_file chess_pkg.vhd VHDL PATH chess_pkg.vhd
add_fileset_file bitboard_movegen.vhd VHDL PATH bitboard_movegen.vhd
add_fileset_file lfsr_selector.vhd VHDL PATH lfsr_selector.vhd
add_fileset_file chess_accel_avalon.vhd VHDL PATH chess_accel_avalon.vhd TOP_LEVEL_FILE

#
# connection point clock
#
add_interface clock clock end
set_interface_property clock clockRate 0
set_interface_property clock ENABLED true
set_interface_property clock EXPORT_OF ""
set_interface_property clock PORT_NAME_MAP ""
set_interface_property clock SVD_ADDRESS_GROUP ""

add_interface_port clock clk clk Input 1

#
# connection point reset
#
add_interface reset reset end
set_interface_property reset associatedClock clock
set_interface_property reset synchronousEdges DEASSERT
set_interface_property reset ENABLED true
set_interface_property reset EXPORT_OF ""
set_interface_property reset PORT_NAME_MAP ""
set_interface_property reset SVD_ADDRESS_GROUP ""

add_interface_port reset reset reset Input 1

#
# connection point avalon_slave_0
#
add_interface avalon_slave_0 avalon end
set_interface_property avalon_slave_0 addressUnits WORDS
set_interface_property avalon_slave_0 associatedClock clock
set_interface_property avalon_slave_0 associatedReset reset
set_interface_property avalon_slave_0 bitsPerSymbol 8
set_interface_property avalon_slave_0 burstOnBurstBoundariesOnly false
set_interface_property avalon_slave_0 burstcountUnits WORDS
set_interface_property avalon_slave_0 explicitAddressSpan 0
set_interface_property avalon_slave_0 holdTime 0
set_interface_property avalon_slave_0 linewrapBursts false
set_interface_property avalon_slave_0 maximumPendingReadTransactions 0
set_interface_property avalon_slave_0 readLatency 0
set_interface_property avalon_slave_0 readWaitTime 1
set_interface_property avalon_slave_0 setupTime 0
set_interface_property avalon_slave_0 timingUnits Cycles
set_interface_property avalon_slave_0 writeWaitTime 0
set_interface_property avalon_slave_0 ENABLED true
set_interface_property avalon_slave_0 EXPORT_OF ""
set_interface_property avalon_slave_0 PORT_NAME_MAP ""
set_interface_property avalon_slave_0 SVD_ADDRESS_GROUP ""

add_interface_port avalon_slave_0 avs_address address Input 5
add_interface_port avalon_slave_0 avs_write write Input 1
add_interface_port avalon_slave_0 avs_writedata writedata Input 32
add_interface_port avalon_slave_0 avs_read read Input 1
add_interface_port avalon_slave_0 avs_readdata readdata Output 32
set_interface_assignment avalon_slave_0 embeddedsw.configuration.isFlash 0
set_interface_assignment avalon_slave_0 embeddedsw.configuration.isMemoryDevice 0
set_interface_assignment avalon_slave_0 embeddedsw.configuration.isNonVolatileStorage 0
set_interface_assignment avalon_slave_0 embeddedsw.configuration.isPrintableDevice 0
