# Progress

## Versions

- **1.8.1.** An AppImage with an icon for Linux.
- **1.8.0.** Replay: the minute (or 10) before an issue plays on the Overview diagram and ends where the recording does. Parts, issues and sensor charts grow into their own view and fold back.
- **1.7.1.** Icons in the menus. Settings, Look: icons and names, only icons with the name on hover, or only names. In a narrow window the names give way by themselves.
- **1.7.0.** A livelier Overview: case fans at their real pace, heat on parts, the power the CPU and GPU draw. An opening animation. Settings, Look with a color of your own.
- **1.6.0.** Apps, Startup shows how long each start took. When starts get longer, Issues says since when and what may be behind it.
- **1.5.1.** When the window opens, Blackbox asks about a new version: update, not now, skip, or see the code. The update shows its progress and the same window continues in the new version.
  Fixed: on Windows, versions 1.3.0 to 1.5.0 can't install an update from the window, because they didn't wait for the approval. They need the new file once.
- **1.5.0.** Freezes get caught by themselves, going back to the previous driver and checking whether it helped, Android phones over a cable, a tray icon and sudden power-offs on Linux, fan control on Nuvoton chips after a separate approval. Fixed English texts: the decimal point in “0.1% low” and “once an hour” in Cooling. Large disks are shown in TB.
- **1.4.0.** English is the original language, Polish and German are translations, and setup starts with the choice. Updates come from the `download` branch on GitHub. Autostart also works on a fresh Windows account.
- **1.3.0.** Blackbox finds new versions and installs them on a click, also when it runs straight from a downloaded file.
- **1.2.1.** With two graphics cards it reads the dedicated one. On Linux it reads NVIDIA cards.
- **1.2.0.** Navigation: one click enters a folder, folders have addresses, tabs remember their place. Storage in three parts.
- **1.1.0.** Storage from scratch: a list of what can safely be freed, marks on folders, no deleting of the system and programs.
- **1.0.1.** SATA disks: a button that reads all disks, two more ways to read them, and a reason when one refuses.
- **1.0.0.** Apps, Fresh install, Cooling, Disks, freeze recording, FPS, installer, simple mode.

## Making a release

1. The number in `main.go` and `assets/resources.rc`, what's new in `packaging/news.json` in three languages.
2. `packaging/release.sh` with the private key.
3. The files from `dist/release` go to the `download` branch: into a folder named after the version, plus `blackbox.exe`, `blackbox`, `Blackbox.AppImage` and `release.json` at the top. Installed copies read `release.json` from there.

## Decisions

- Blackbox asks GitHub about new versions only after you agree. The question comes once.
- Leftovers after a program: only the exact name of the program or publisher, no registry. Fewer found, none of someone else's deleted.
- pacman updates only the whole system.
- A profile doesn't turn on network checks.
- Blackbox doesn't install drivers or change the BIOS (XMP), it only says in Check what is missing. The only change it can make to a driver is going back to the version Windows kept.
- Cooling is a separate service, because Sensors must not take any commands.
- Nuvoton on Windows can write only after a separate approval that says nobody has confirmed it yet. The registers agree with the Linux kernel and LibreHardwareMonitor. When someone confirms a board, the approval can go away for it.
- Going back to a driver is limited to graphics, network, sound and Bluetooth. A bad disk or chipset driver could leave a system that doesn't start.
- Orange always means an issue, so it can't be chosen as the color of the window. A color too dark for black text gets lighter by itself.
- A slower start needs four starts on each side and a difference larger than the usual spread. Late is better than a false alarm.
- Replay shows only recorded samples. Between them the line is smoothed, but the numbers never are. After a sudden power-off it ends at the last sample, because the system learns about it only from the next start, and up to 10 s before the cut may be missing.
- A freeze is written down only after it happens. Blackbox doesn't keep a constant recording of the kernel.
- The main graphics card is always the dedicated one, and memory decides only after that, because an integrated card can reserve more than a dedicated one has. If the main card can't be read, the window says “no reading”
  instead of showing the other one.
- An NVIDIA card goes through its own driver (NVML), so its thermal protection keeps working.
- Recordings from versions with Polish sources are converted while reading, so the change of language doesn't look like a change in the system.

## Not checked on real hardware

- **every write to real fans and a pump**, including handing back control after sleep and after killing the service,
- choosing the main card on a computer with a dedicated and an integrated one, and reading through a real nvidia-smi on Linux,
- **fan control on every Nuvoton board**,
- going back to a previous driver, because the test machines have none to go back to,
- the log of Windows starts on a real desktop computer; the test machine is a server and may have none,
- a real Android phone; the answers are parsed according to the source code of Android,
- the tray icon on a real KDE or GNOME desktop,
- counting frames in a real game, adding an account to the group,
- recording a freeze through ETW, the stack in real minidumps,
- SMART of SATA disks through the service and Deep scan, the speed test on Windows,
- installing, updating and removing programs from the window, “one approval for everything” with a real UAC prompt,
- restoring a profile on a fresh system; pacman, dnf and Flatpak,
- Tuning that needs an administrator, Maintenance, the stability test, Game boost, cleaning on a real disk,
- boards other than the Gigabyte B550 AORUS ELITE V2.

Installing, updating (also the whole way from the click in the window to the new version) and uninstalling Blackbox itself is tested on a real Windows by GitHub Actions with every change.
