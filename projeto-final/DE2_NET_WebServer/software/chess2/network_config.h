/*
 * network_config.h
 *
 * Fallback static network settings for NicheStack's get_ip_addr(), used only
 * when DHCP is disabled (or fails) and no valid settings are present in
 * flash. Edit these to match your network, or enable DHCP_CLIENT in the
 * BSP's NicheStack settings (System Library Properties) to ignore them.
 *
 * (These constants originally lived in the generic Simple Socket Server
 * tutorial's simple_socket_server.h, split out here so this project does not
 * need to drag in that file's unrelated LED-blinking/telnet-menu
 * scaffolding -- see network_utilities.c.)
 */

#ifndef NETWORK_CONFIG_H
#define NETWORK_CONFIG_H

#define IPADDR0 10
#define IPADDR1 3
#define IPADDR2 2
#define IPADDR3 175

#define GWADDR0 10
#define GWADDR1 3
#define GWADDR2 2
#define GWADDR3 254

#define MSKADDR0 255
#define MSKADDR1 255
#define MSKADDR2 255
#define MSKADDR3 0

#endif /* NETWORK_CONFIG_H */
