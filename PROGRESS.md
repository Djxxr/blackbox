# Progress

## Versions

- **Next.** Fixed English texts: the decimal point in “0.1% low” and “once an hour” in Cooling. Large disks are shown in TB.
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
3. The files from `dist/release` go to the `download` branch: into a folder named after the version, plus `blackbox.exe`, `blackbox` and `release.json` at the top. Installed copies read `release.json` from there.

## Decisions

- Blackbox asks GitHub about new versions only after you agree. The question comes once.
- Leftovers after a program: only the exact name of the program or publisher, no registry. Fewer found, none of someone else's deleted.
- pacman updates only the whole system.
- A profile doesn't turn on network checks.
- Blackbox doesn't change drivers or the BIOS (XMP), it only says in Check what is missing.
- Cooling is a separate service, because Sensors must not take any commands.
- Nuvoton on Windows stays read-only: without a board to test on, writing would be guessing.
- The main graphics card is always the dedicated one, and memory decides only after that, because an integrated card can reserve more than a dedicated one has. If the main card can't be read, the window says “no reading”
  instead of showing the other one.
- An NVIDIA card goes through its own driver (NVML), so its thermal protection keeps working.
- Recordings from versions with Polish sources are converted while reading, so the change of language doesn't look like a change in the system.

## Not checked on real hardware

- **every write to real fans and a pump**, including handing back control after sleep and after killing the service,
- choosing the main card on a computer with a dedicated and an integrated one, and reading through a real nvidia-smi on Linux,
- counting frames in a real game, adding an account to the group,
- recording a freeze through ETW, the stack in real minidumps,
- SMART of SATA disks through the service and Deep scan, the speed test on Windows,
- installing, updating and removing programs from the window, “one approval for everything” with a real UAC prompt,
- restoring a profile on a fresh system; pacman, dnf and Flatpak,
- Tuning that needs an administrator, Maintenance, the stability test, Game boost, cleaning on a real disk,
- boards other than the Gigabyte B550 AORUS ELITE V2.

Installing, updating and uninstalling Blackbox itself is tested on a real Windows by GitHub Actions with every change.
