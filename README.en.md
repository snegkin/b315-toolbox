[Русский](README.md) | **English**

# B315 Toolbox

A new control page for the **Huawei B315s-22** router (MTS 8212FT, MegaFon and other versions) with modified firmware. The stock page stays in place, the new one opens next to it: `http://192.168.8.1:5080`. A “Toolbox” link appears in the menu of the stock page.

The page and the installer are in Russian and English. The page takes the language from the browser; the switch is at the bottom of the menu and on the login page, and your choice is remembered.

![Home page](docs/img/en/home.png)

## Features

- **Home**: SIM card number (if stored on the card), IP address, connection check to websites directly and through the VPN, a warning if the carrier has blocked the internet.
- **Monitoring**: charts of the CPU, memory, network, connections, firewall, USB drive and temperature: live, for an hour and for a day. Processes, partition usage, network interfaces. The history is kept in RAM and can be turned off.
- **Modem**: signal with explanations of each value, cells around, the base station on the 4cells.ru map, carrier aggregation, band selection, 4G cell lock, access point (APN), carrier lock and its removal without a code, model, firmware and IMEI.
- **Antennas**: live SINR and RSRP chart, comparison of antenna spots and positions, choice of built-in or external antennas.
- **SMS & USSD**: read, send and delete messages, carrier requests and ready-made “Balance”, “Remaining packages” and “My number” buttons for MTS, MegaFon, Beeline, t2, Yota and other Russian carriers.
- **AT commands**: a console and a reference with explanations.
- **Home network**: reserved addresses, device names, Wake-on-LAN, DHCP settings: range, lease time, DNS.
- **Wi-Fi**: up to four networks, each with its own name, password and security. Guests and cameras can be separated from the home network.
- **Firewall**: rules for incoming connections from the internet (ping, ports, addresses), blocks for devices, port forwarding, turning SIP off.
- **VPN**: xray or sing-box, Happ subscriptions and regular links (vless, vmess, trojan, ss, hysteria2), WireGuard from a `.conf` file or `wireguard://` links (xray only; AmneziaWG is not supported). It can turn on only when the carrier enables whitelists (when only approved sites open), for all or selected devices.
- **Entware**: Linux programs in the internal memory or on a USB drive (file managers, SSH, Python and more); search, install and remove packages right on the page.
- **Extras**: AdGuard Home, fixed TTL, USB drive sharing (NTFS, exFAT, FAT32), scheduled restart, installing, moving and removing programs.
- **Update**: with a button or automatically, with a changelog. It also shows whether the dangerous stock firmware updates are turned off.
- **Access**: telnet and ADB can be turned off completely, and telnet can also be protected with a password.

Everything that changes how the router works can be turned off on the page. AdGuard, VPN, Entware and drive sharing are off after installation.

## Screenshots

The data in the screenshots is made up. Click a screenshot to enlarge it.

<table>
<tr>
<td width="50%" valign="top"><b>Modem</b>: signal, cell, bands, cell lock and APN<br><a href="docs/img/en/modem.png"><img src="docs/img/en/modem.png" alt="The Modem section"></a></td>
<td width="50%" valign="top"><b>VPN</b>: subscriptions, servers and their latency<br><a href="docs/img/en/vpn.png"><img src="docs/img/en/vpn.png" alt="The VPN section"></a></td>
</tr>
<tr>
<td width="50%" valign="top"><b>Extras</b>: ads, TTL, USB drive, programs, schedule<br><a href="docs/img/en/extras.png"><img src="docs/img/en/extras.png" alt="The Extras section"></a></td>
<td width="50%" valign="top"><b>Entware</b>: finding and installing programs<br><a href="docs/img/en/entware.png"><img src="docs/img/en/entware.png" alt="The Entware section"></a></td>
</tr>
<tr>
<td width="50%" valign="top"><b>Home network</b>: devices and reserved addresses<br><a href="docs/img/en/network.png"><img src="docs/img/en/network.png" alt="The Home network section"></a></td>
<td width="50%" valign="top"><b>Firewall</b>: blocks and port forwarding<br><a href="docs/img/en/firewall.png"><img src="docs/img/en/firewall.png" alt="The Firewall section"></a></td>
</tr>
<tr>
<td width="50%" valign="top"><b>SMS & USSD</b>: messages, balance and other requests<br><a href="docs/img/en/sms.png"><img src="docs/img/en/sms.png" alt="The SMS and USSD section"></a></td>
<td width="50%" valign="top"><b>AT commands</b>: modem replies and the reference<br><a href="docs/img/en/at.png"><img src="docs/img/en/at.png" alt="The AT commands section"></a></td>
</tr>
<tr>
<td width="50%" valign="top"><b>Access</b>: telnet and ADB<br><a href="docs/img/en/access.png"><img src="docs/img/en/access.png" alt="The Access section"></a></td>
<td width="50%" valign="top"><b>Antennas</b>: live signal chart and comparison of spots<br><a href="docs/img/en/antennas.png"><img src="docs/img/en/antennas.png" alt="The Antennas section"></a></td>
</tr>
<tr>
<td width="50%" valign="top"><b>Update</b>: with a button or automatically, the changelog<br><a href="docs/img/en/update.png"><img src="docs/img/en/update.png" alt="The Update section"></a></td>
<td width="50%" valign="top"><b>Monitoring</b>: load, memory, network, processes<br><a href="docs/img/en/monitor.png"><img src="docs/img/en/monitor.png" alt="The Monitoring section"></a></td>
</tr>
<tr><td width="50%" valign="top"><b>Wi-Fi</b>: several networks with their own passwords<br><a href="docs/img/en/wifi.png"><img src="docs/img/en/wifi.png" alt="The Wi-Fi section"></a></td>
<td width="50%"></td></tr>
</table>

## The router

A home 4G router that costs about 1500–2500 ₽ second-hand in Russia.

| | |
|---|---|
| CPU | HiSilicon Balong Hi6930, ARM Cortex-A9, about 600 MHz |
| RAM | 134 MB available to the system, no swap |
| Flash | 512 MB NAND, a 180 MB partition is available for add-ons |
| System | Android Linux kernel 3.4.5 |
| Mobile network | LTE Cat 4 (up to 150/50 Mbps): B1, B3, B7, B8, B20, B38; 3G: 900 and 2100 MHz; 2G |
| Wi-Fi | Broadcom BCM43217, 802.11n, 2.4 GHz only, 2×2 |
| Ethernet | 4 RJ-45 ports, 1 Gbps, one of them is LAN/WAN |
| USB | USB 2.0 |
| Phone | RJ-11, not in all versions |
| Antennas | built-in, plus two SMA connectors for external ones |
| SIM | one, full size (mini-SIM) |

The CPU, memory, bands and Wi-Fi were read from the router itself, the rest comes from sellers’ descriptions. Versions for different carriers may differ.

**Strengths**

- A modem, a router, gigabit ports, USB and external antenna connectors for this price.
- The main bands of Russian carriers, including B20 and B8 for remote places.
- A lot of flash memory for this class: 512 MB, while many inexpensive routers have 16–128 MB.
- Cell and band lock, full access to AT commands and to the system.

**Weaknesses**

- 2.4 GHz Wi-Fi only: in an apartment building this is often the main bottleneck. A cable or a separate access point helps.
- LTE Cat 4 without carrier aggregation: no more than 150 Mbps, and on a busy tower newer modems are noticeably faster.
- Little RAM and a weak CPU: AdGuard and the VPN together work at the limit, do not expect a fast VPN.
- An old 3.4 kernel, no security updates from Huawei, no OpenWrt. Do not expose its services to the internet.
- Modified firmware is required, and not every stock version is easy to switch from. When buying a used router, check that the carrier lock is removed and the IMEI is original.

**Good for:** a country house, a garage, a backup connection, a small apartment. **Not for:** a large apartment with dozens of devices, gaming and 4K over Wi-Fi, a fast VPN.

## What fits without a USB drive

Measured on the router, already unpacked:

| Part | Space |
|---|---|
| Page, modem, SMS, AT commands, firewall | 7 MB |
| AdGuard Home with a filter list | 38 MB |
| USB drive support (Samba, NTFS, exFAT) | 29 MB |
| Entware without extra packages (on a USB drive: 2 MB) | 14 MB |
| xray | 29 MB |
| sing-box | 37 MB |
| **Everything** | **154 MB** |

- **More than 165 MB free in the partition**: by calculation everything fits in the internal memory, no USB drive is needed.
- **Leftovers of firmware updates in the partition** (usually `/online/firmware1*.bin`, about 80 MB): about 97 MB is free. The page, AdGuard and one more part fit: either xray or drive support. If you need both drives and the VPN, the VPN program goes to a USB drive. The leftovers can be removed: there is an item in the installer and on the page (“Extras”, the “Programs” card). The router needs them only while the firmware is being upgraded.
- The installer shows how much space is free and how much is needed, and lets you choose the internal memory or a USB drive for Entware, xray and sing-box; otherwise the place is chosen automatically. It does not delete files that are not its own.
- Later you can move them from the internal memory to a USB drive and back: “Extras”, the “Programs” card, the “⋮” menu. Entware moves together with its packages.
- Programs are also installed and removed there without a computer: the router downloads them from GitHub (5–14 MB each) and verifies the checksum. If GitHub is blocked by a whitelist, you need a working VPN or the installer on a computer.
- A USB drive can be erased and formatted to FAT32 there too: the “⋮” menu of the drive. Everything on it will be lost.
- **Only file sharing** does not work without a USB drive.

Flash memory does not replace RAM: you can install both xray and sing-box, but only the one you choose runs.

## Requirements

- A Huawei B315s-22 with the modified rust3028 firmware and open telnet. Tested on 21.333.01.00.00. The program can prepare a router with stock firmware itself, see below.
- A computer connected to the router by cable or Wi-Fi.
- A USB drive (FAT32, exFAT or NTFS) if Entware (it needs at least 612 MB on the drive) or the VPN does not fit in the internal memory. Files on it are not touched, a `b315` folder is created.

## Installation

1. Download the archive for your system from **Releases** and unpack all of it.
2. Run `b315-setup.exe` on Windows (a window opens) or `./b315-setup-linux` in a Linux terminal (a menu opens).
3. Check what to install. No internet is needed for the installation.
4. Open `http://192.168.8.1:5080` and log in with the password of the stock page.
5. In the “Access” section, close telnet or set a password for it: until then anyone in the home network can get into the router.

Windows may warn about an unknown publisher: the program is not signed.

The installer window opens in Edge, Chrome or another browser, but it works only on your computer and needs no internet. On Linux, `-gui` opens the same window. For a menu in the console instead of the window on Windows: `b315-setup.exe -gui=false`. If there is no suitable browser, the menu with checkboxes appears in the console by itself.

The installer uses the language of the system; to choose it yourself, add `-lang en` or `-lang ru`.

Updating: the “Update” section at the bottom of the menu (in 1.4.4, a card in “Extras”). **Automatic updates are on by default**: once a month, at 03:00. You can change the interval and time, “Never” turns them off. The page and its services are updated this way, while AdGuard, xray, sing-box, Samba and Entware are updated by the installer. If GitHub is blocked by a whitelist, turn on the VPN. From versions older than 1.4.4, run the new installer, your settings will be kept. Removal: the button in the installer window or the item in its menu. It restores the saved factory files.

Without questions: `b315-setup-linux -parts base,agh,usb,entware,xray,sing-box`, `b315-setup-linux -remove`. Location for Entware and the VPN: `-place int` or `-place usb`. To remove the firmware upgrade leftovers: `-parts junk`. If the router address was changed, the installer looks for it in the networks of the computer and asks if it is not found. To set it right away: `-host 192.168.1.1` (there is no search with `-parts` and `-remove`).

## A router with stock firmware

The program writes the modified firmware through the regular update of the stock page: the case is not opened and no USB cable is needed.

> **This method is experimental.** It is based on instructions from 4PDA (a Russian forum) and was tested only on a simulated router. There is a risk that the router will stop booting. If you try it on a real one, tell us in Issues which version you switched from.

**Suitable** firmware versions are 21.318 and later that end in `.143`, `.983` or `.1096`. The version is shown on the stock page in the device information. You cannot switch this way from 21.311, 21.313 and 21.316, the 4PDA topic describes other methods for them.

1. Download the firmware from the [B315 topic on 4PDA](https://4pda.to/forum/index.php?showtopic=700481) (in Russian). It is not included in the archive because it is not ours.
   - `B315s-22_Update_21.333.01.00.00_M_A_01.10_for_.983.bin` (or `.143`, `.1096`: the same as the end of your version)
   - `B315s-22_Update_21.333.01.00.00_M_AT_04.10.bin`
   - `B315s-22_Update_WEBUI_21.313.05.00.00_Mod1.7.bin`
2. Put them in the `firmware` folder next to the program.
3. Connect the router **by cable**, run the program and agree to prepare the router. You will need the password of the stock page.
4. Do not turn off the router until the program finishes: there will be three writes and three restarts. If something is interrupted, run it again and it will continue from the right place.

Before writing, the program checks the model, the version and the checksums of the files. If something does not match, the router stays as it was. The program does not change the carrier lock or the IMEI. You can remove the lock later on the page, in the “Modem” section.

## Good to know

- The page has the same password as the stock one. It is stored on the router and is needed for SMS, USSD, APN and antennas, which are handled by the stock software. The password is changed on the stock page.
- If the stock software is not responding, the password you used last time will work.
- VPN subscriptions and keys are also stored only on the router, the page does not show them.
- VPN subscriptions are downloaded directly first, and through the VPN if that fails. With “Download only through the VPN” checked there are no direct requests, but a working server is needed first. Each subscription has its own settings and HWID data, you are asked for them when adding it.
- “Configure” in the “⋮” menu of a subscription changes its name, link and download method, sets separate HWID data for it, or turns it off for a while.
- If a subscription is tied to a device, enter the device details in “Shared HWID data” or in the settings of the subscription.
- On a USB drive Entware is kept in one file, `b315/entware.img`, so the drive does not have to be formatted. On NTFS the file grows up to 2 GB as it fills, on FAT32 and exFAT it takes 512 MB at once. The file is not visible over the network.
- The Entware package server may be blocked by the carrier’s whitelist. Turn on the VPN then: packages will be downloaded through it.
- Before unplugging the drive, press “Eject” in “Extras” or turn Entware off. After a power failure the file is checked and repaired automatically, but whatever was being written at that moment may be lost.
- While Entware is on, new incoming TCP connections from the internet to the router itself are closed. Port forwarding to devices works as before.
- When RAM runs out, AdGuard is stopped first, then the VPN, and the router itself keeps working.

Building is described in [docs/BUILD.md](docs/BUILD.md) (in Russian), third-party programs and their licenses are listed in [THIRD-PARTY.md](THIRD-PARTY.md) (in Russian). The translation is in [lang/en.tsv](lang/en.tsv), corrections are welcome. The project code is under the MIT license. Use at your own risk.
