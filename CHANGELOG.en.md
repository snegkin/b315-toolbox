# Changelog

## 1.5.4
- The Update section now shows whether stock firmware updates are allowed, both automatic ones and those forced by the server, and lets you turn them off. Keep both boxes unticked: a stock update replaces the modified firmware, and the router may stop booting.

## 1.5.3
- A firmware upgrade leaves its files in the memory of the router, about 80 MB. They are now shown in “Extras”, the “Programs” card, and can be removed there. Firmware files are found in any folder and under any name, the list is shown before the removal. The installer has this item too.
- In “Antennas”, SINR and RSRP are now on one chart, in different colors and with a legend. A note explains that these are two readings of the same signal, not two antennas. Point at the chart to see the readings and the cell at that moment next to the cursor. The chart shows the last five minutes and no longer starts from scratch after a page reload.

## 1.5.2
- The Windows installer opens in a window: check the parts you need, choose the location for Entware and the VPN, and see what the program is doing and how many percent are done. Removal is there too. If there is no browser, a menu with checkboxes appears in the console.
- On Linux the installer shows a menu with checkboxes right in the terminal. `-gui` opens the same window as on Windows.
- If the router address was changed, the installer finds it by itself or asks for it instead of closing.
- The installer warns in advance if the selection may not fit in the memory of the router.

## 1.5.1
- The new “Wi-Fi” section: up to four networks, each with its own name, password and security. The name can be hidden and the devices of a network isolated from each other.
- An additional network can be separated from the home one: internet only (for guests), internet without access to home (for cameras and smart home), no internet (for cameras with a recorder), or separate from everything.
- The “Toolbox” link in the menu of the stock page is now bright and easy to notice.
- Home network: DHCP settings. Address range, lease time, custom DNS servers, turning it off.
- Monitoring: a plugged-in USB drive is now listed under partition usage even when it is not mounted.

## 1.5.0
- The new “Monitoring” section: charts of the CPU, memory, mobile internet, Wi-Fi, cable, connections, firewall, USB drive, temperature and more. Live, for an hour and for a day.
- It also shows processes, partition usage, firewall counters and all network interfaces.
- Installing programs from the page works again: the files for it are now part of this release.

## 1.4.6
- The page and the installer are now available in English. The language is taken from the browser; the switch is at the bottom of the menu and on the login page, and your choice is remembered.
- Installer: all file names in the archives now use Latin letters.

## 1.4.5
- Programs can be installed and removed right on the page: “Extras”, the “⋮” menu. Install only what you need. Files are downloaded from GitHub, and an interrupted download resumes.
- Storage bar: each program has its own color.
- A USB drive can be formatted to FAT32 on the page.
- Updates and the changelog now have their own page at the bottom of the menu.
- Automatic updates are on by default: once a month, at 03:00. You can change the interval and time or turn them off.
- The carrier lock is shown in “Modem details”.
- The subscription settings window no longer changes its height.

## 1.4.4
- The page and services are updated with a button or on a schedule. Updates are signed, and the previous version is restored if something fails.
- VPN: a window with the progress of the server check.
- VPN: a “⋮” menu for subscriptions. Downloading through the VPN and HWID data are set separately for each subscription.
- Modem: base station on the 4cells.ru map, model, firmware and IMEI.

## 1.4.3
- Modem: shows whether the router is locked to a carrier. The lock can be removed without a code. Not yet tested on a locked router.
- SMS & USSD: the “My number” button for Rostelecom.

## 1.4.2
- Firewall: rules for incoming connections from the internet, ping replies can be allowed.
- VPN: the “Show working only” checkbox, IP addresses in the device list.
- Modem: explanations for RSRP, SINR, RSRQ and RSSI, carrier aggregation is shown.
- AT commands: the reference is split into tabs.

## 1.4.1
- Log in with the password of the router’s stock page, the separate password is no longer needed.
- The “Antennas” section with a live signal chart and comparison of spots.
- USSD requests, access point (APN) selection, SIM card number, website connection check.
- VPN: server check while the VPN is off, downloading subscriptions through the VPN, subscription settings.
- Fixed error 100003 when opening SMS and the empty list of USB drives.

## 1.4.0
- Entware can be installed to the internal memory. Programs are moved to a USB drive and back on the page.

## 1.3.0
- Entware on a USB drive: search, install and remove packages on the page.

## 1.2.0
- WireGuard from a .conf file and links, fixed logging in to SMS.

## 1.1.2
- A “Toolbox” link in the menu of the stock page.

## 1.1.1
- Removed unnecessary warnings in the “AT commands” section.

## 1.1.0
- The installer can prepare routers with stock firmware. Not yet tested on a real stock router.

## 1.0.0
- First version.
