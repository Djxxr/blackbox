<p align="center">
  <img src="assets/icon.svg" width="140" alt="Blackbox logo">
</p>
<h1 align="center">Blackbox</h1>
<p align="center">Open source PC toolkit for Windows and Linux</p>

The app speaks **English, Polish and German**: it asks on first launch, and you can change it in Settings, General.

Blackbox helps you find out why a computer froze, showed a Blue Screen or turned itself off, and why a program crashed. It reads the Event Log, measures
the load and explains it in plain words. It also installs and removes programs, sets a computer up after a format, watches your disks, controls fans and counts FPS.
One file, no account, no ads.

**This is not an antivirus.** Blackbox doesn't look for malware, doesn't tell you whether something is safe and doesn't replace dedicated security protection.
Keep Defender or whatever you use turned on.

## Download

| | |
|---|---|
| Windows | [blackbox.exe](https://github.com/Djxxr/blackbox/raw/download/blackbox.exe) |
| Linux | [blackbox](https://github.com/Djxxr/blackbox/raw/download/blackbox) |

On first launch Blackbox asks whether it may check for new versions once a day. When there is one, an “Update” button appears at the top of the window. It installs only when you click.

## Running it

It works without installing, straight from the file. You can install it in **Settings, About** or with `blackbox install`. On a computer you keep it's worth doing:
the file goes to a place only an administrator can write to, so nobody can swap it, and Blackbox appears in the menu and on the list of programs.
Uninstall it in Windows Settings or with `blackbox uninstall`. That also removes its services, gives the fans back to the BIOS and asks about the recordings.

**Windows:** open `blackbox.exe`. It sits next to the clock: the left button opens the window, the right one a menu.
Windows may warn about an unknown publisher, because the file isn't signed with a paid certificate.

**Linux:** `chmod +x blackbox && ./blackbox`. `./blackbox menu` adds it to the program menu. There is no tray icon on Linux yet.
Once installed, the command is called `blackbox-pc`, because `blackbox` is also a window manager.

Crashes from the last 30 days show up right away, because they come from the Event Log. Measurements exist only for the time Blackbox was running,
so it's worth turning on autostart.

At first it runs in **simple mode**: the menu has only the most important places, and “Show everything” reveals the rest. Nothing is turned off, and `Ctrl+K` finds everything.

## What's inside

- **Overview:** a live diagram of the computer. Parts where something happened are orange. The bar at the bottom takes the diagram back to a chosen day.
- **History:** **Issues** (crashes, Blue Screens, sudden power-offs, disk and hardware errors, repeats grouped) and **Timeline** (CPU, RAM, disk, GPU and network on one axis with events).
- **Hardware:** **Sensors** (temperatures, voltages, fans, battery), **Cooling** (fan and pump control), **Disks** (health with history, and speed) and **Stability** (a test under load).
- **System:** what changed between two days, **Network** (network or computer?) and the whole **Event Log** with descriptions of known entries.
- **Apps:** installing, updating and removing programs, **Fresh install** (before and after a format), startup and running programs.
- **Optimize:** what is worth improving, why the computer is slow right now, settings and services with undo, Game boost, disk space and system repair tools.
- **Settings:** language, simple or full mode, notifications, how often to measure, history, and what Blackbox may read.

`Ctrl+K` finds an issue, a program or a setting. `Backspace`, `Alt+←` or the side mouse button goes back exactly where you came from, scroll included.
`Alt+1` to `Alt+7` switches tabs.

## Facts and leads

Every issue keeps two things apart: what the system recorded or Blackbox measured, and possible causes. Each cause has a reason and a strength: weak lead, possible
or strong lead. There is no “certain” on this scale, on purpose. Sometimes the honest answer is that this data doesn't tell.

## Sensors

| | Linux | Windows |
|---|---|---|
| CPU temperature and power | yes, if the kernel reports them | with the PawnIO driver |
| Board voltages and fans | yes, if the board has a driver | with the PawnIO driver |
| GPU | AMD, NVIDIA (through nvidia-smi), partly Intel | NVIDIA, AMD and Intel |
| Battery | yes | yes |

Windows shows CPU and board sensors only to programs with a kernel driver. Blackbox has none of its own, because Windows requires Microsoft's signature. Instead, setup and
Settings, Sensors offer **PawnIO**: a free, signed, open source driver that LibreHardwareMonitor uses too. Winget installs it after a click and your approval in the Windows prompt.

It comes with the **Blackbox Sensors** service. The service runs as administrator, so it does as little as possible: it lives in Program Files, has no port and takes no commands,
keeps two system privileges, and publishes its readings in memory that others can only read. The only things it writes to the chips on the board are the register and bank number and the
read unlock. If the computer turns off in the first minute of its work, it holds back at the next start and waits for your decision. One button removes it.

AMD Ryzen and Intel Core processors and popular ITE and Nuvoton chips are supported. Voltage names and scales are known for about 200 boards. On others you see only the voltages
every manufacturer wires the same way. The FACEIT anti-cheat may block PawnIO.

Without the driver, Blackbox can read from LibreHardwareMonitor (Remote Web Server, port 8085) or HWiNFO (Shared Memory Support) if one is running. It asks only this computer, `127.0.0.1`.

## Cooling

Curves for fans and the pump, driven by the CPU, GPU or board sensor, or several at once. Off by default: after installation the service only reads, and the first write to the hardware
happens when you click Enable.

- **Three profiles**: Silent, Normal, Gaming. They can switch by themselves for a chosen game.
- **Preview** runs the curve through the temperatures recorded last week and tells how fast the fan would spin and how often you would hear a change.
- **Measure** lowers the speed step by step and records real RPM, when the fan stalls and at what percentage it starts.
- **Find** changes the speed of one fan for a moment, so you can see and hear which one it is.

Safety comes before silence, and the service enforces it, not the window:

- The CPU or GPU at 90°C, a missing sensor or a stuck fan mean 100%. From 70°C the curve has a rising minimum.
- The pump runs at 70% or more and can't stop, also while measuring. Headers with “Pump” or “Optional” in the name count as pumps until you say otherwise.
- An error, sleep, exit and shutdown hand control back to the BIOS. If the service goes silent for 5 seconds, a separate process ends it and restores the board's original settings.
- If another program changes the speed too, Blackbox steps back instead of fighting it.

It writes only to hardware it positively recognizes: ITE IT8686E, IT8688E and IT8689E chips on Gigabyte boards with a known header layout, NVIDIA cards through their driver (Windows),
and what the kernel exposes on Linux. Everything else is read-only, including Nuvoton chips on Windows. [FanControl](https://getfancontrol.com) supports more boards today.
If the whole computer hangs, the fans stay at their last speed until a restart, as in any program of this kind.

## Why it breaks

- **Catch a freeze** (Optimize, Slowdown) measures drivers and disks for 1, 5 or 15 minutes and names what was running during a hitch. On Windows it listens to kernel events (ETW), the
  same ones LatencyMon uses, so it needs an administrator. On Linux, PSI and a standard account are enough.
- **Since when** shows, for each issue, the first time after a quiet period and what changed in the week before, with arguments for and against. It stays silent when the trouble has
  always been there or there is too little data.
- **Minidumps** are compared after a Deep scan: the code, the file where the error occurred and the drivers on the stack. That is less than WinDbg with symbols, but about as much as
  BlueScreenView, and a driver that keeps coming up is easy to see.

## Disks

Wear, running hours, errors and reallocated sectors of each disk, with history. You get a warning when something grows, not only when the disk itself decides it is dying. NVMe disks give
part of the data to a standard account, SATA disks only to an administrator, so on Windows the Blackbox Sensors service keeps the history. On Linux, Deep scan reads disk health with `smartctl`.

The speed test works on its own 1 GB file and bypasses the cache. Results are close to CrystalDiskMark but not identical, because block sizes and queue depths differ.

## Network or computer?

When turned on, Blackbox pings the router, 1.1.1.1 and 8.8.8.8 every 5 seconds and asks DNS for `example.com` every 30 seconds. That shows which part fails: at home, beyond the
router, DNS or the computer itself. Outages stay on a list you can send to your provider. You can also see how many connections each program has, because Windows can run out of ports.
Blackbox doesn't record the addresses. This is off by default, because it sends something to the internet.

## Stability test

Loads the CPU, RAM and GPU, one by one and then together, and checks whether the same work always gives the same result. It takes 10 minutes, 30 minutes or 2 hours.

- It stops by itself at 98°C on the CPU and 92°C on the GPU, provided Blackbox knows these temperatures.
- Every 5 seconds it records the current stage. If the computer goes down, you can see afterwards what was running.
- It overclocks nothing and changes no settings.
- It doesn't replace MemTest86, because RAM used by the system can't be checked this way. No errors doesn't prove that the computer is fully stable.

## Deep scan

Blackbox normally runs on a standard account. Three things need an administrator and are off by default: SMART, minidumps (Windows) and the boot log.
The system asks for approval every time. A separate process reads only the chosen sources, returns the result and exits. On Linux you need `pkexec` and, for SMART, `smartctl`.

## Optimize

- **Check** looks at this computer, not at a generic list of tips: missing drivers, updates long overdue, refresh rate, RAM speed, free space, power plan, temperatures and needless
  startup programs. If the hardware reports errors, it sends you there first and talks about speed later.
- **Tuning** is a closed list of settings. Each one says what you gain and what you lose. Changes are saved together with one button, and each can be undone to its previous value.
- **Games** measures average FPS, 1% low and stutters, and checks what the system was doing at each one. It names a reason only if it was clearly more common during stutters than in the
  rest of the game. Frames are counted from Windows events, like PresentMon does, so nothing goes into the game's process. On Linux it reads MangoHud logs.
- **Game profile** turns on a fast power plan, switches the fan profile and makes chosen programs give way while you play, then restores everything, also after a crash.
- **Storage** says what you can safely free: caches of programs and games, files that will be made or downloaded again. The list of places is part of the program, not guessed from size.
  Below it are a list of folders and a map. Every folder is marked: system, program, program data, your files or unknown. The system, installed programs and shared folders such as AppData can't
  be deleted from here. The rest goes to the bin. It also shows what has grown since the last scan, and duplicates, always leaving at least one copy.
- **Maintenance** runs `chkdsk`, `sfc`, `DISM`, `defrag` and `ipconfig`, and on Linux `fstrim`, `journalctl` and `resolvectl`.

There is no RAM or registry cleaning, no turning off protection and no magic FPS tweaks, because they do nothing or do harm.

## Apps

Blackbox has no packages of its own. It hands the work to what the system already knows: `winget` on Windows, and `pacman`, `apt`, `dnf` and Flatpak on Linux.
Installers run without questions and bundled offers, one after another.

- **Removing** runs the program's own uninstaller and then shows folders named exactly like the program or its publisher. Nothing is ticked, and what you choose goes to the bin.
  It doesn't guess similar names and doesn't touch the registry.
- **Arch and CachyOS** update only as a whole, because a partial update breaks the system.

**Fresh install** saves your list of programs, Tuning, startup, Blackbox settings and chosen folders to one `.blackbox` file. It's an ordinary ZIP, so you can open it without Blackbox.
After a format it shows a plan where you can untick any item, and it remembers where it stopped if the computer restarts. Files that look like passwords, keys or tokens and whole browser
profiles are skipped and listed. They are recognized by name and content, so don't treat this filter as a guarantee.

## What Blackbox can change

Only what you click:

- settings and services from the list in Tuning, and startup on your account (can be undone),
- the power plan and the priority of chosen programs during a game (goes back by itself),
- closing a program, emptying the bin, old temporary files and crash dumps (after you confirm),
- files, folders and duplicates chosen in Storage (they go to the bin),
- programs in Apps and folders restored by Fresh install (existing ones go to the bin),
- fan and pump speed after you click Enable in Cooling (goes back to the BIOS),
- Maintenance tasks and the sensor driver (with approval in the system prompt).

It doesn't touch other drivers, Windows protection or the BIOS. For issues it suggests steps but repairs nothing by itself.

## Usage

About 0.1-0.2% of one core and a dozen or so MB of RAM in the background. Eco mode measures every 5 seconds instead of 2. The browser draws the window, so while it is open it costs as
much as one tab.

## Limits

- After a sudden power-off the system doesn't record the reason. Blackbox shows the last measurements but can't establish the cause.
- A minidump shows where the error occurred, not always who is to blame.
- On Linux it needs systemd (`journalctl`), and sees program crashes when `systemd-coredump` is running. It doesn't recognize sudden power-offs and hung windows on Linux yet.
- On Linux a standard account may not see the whole journal. Adding it to the `systemd-journal` group helps.
- Board sensors can be badly scaled. A voltage outside the range is a reason to check it in the BIOS, not proof.
- What was and wasn't checked on real hardware is listed in [PROGRESS.md](PROGRESS.md).

## Terminal

    blackbox issues 7d
    blackbox changes 7d
    blackbox slow 2026-12-20
    blackbox why
    blackbox sensors
    blackbox log 7d
    blackbox install
    blackbox uninstall
    blackbox help

On Windows it works the same way, although the result may appear after the prompt.

## Privacy and security

Recordings stay on the computer and aren't sent anywhere. Details are in [PRIVACY.md](PRIVACY.md) and [SECURITY.md](SECURITY.md).

## For developers

Pure Go, no external libraries. `./build.sh` makes both files in `dist`, `go test ./...` checks them. The rules and a recipe for a new diagnosis are in [CONTRIBUTING.md](CONTRIBUTING.md).

| Folder | Job |
|---|---|
| `internal/meter`, `internal/record` | measuring usage and a recording file that survives a power cut |
| `internal/sensors`, `internal/probe`, `internal/pawn`, `internal/helper` | sensors, reading the processor and board chip, PawnIO, the Blackbox Sensors service |
| `internal/graphics`, `internal/pdh` | graphics cards and Windows counters |
| `internal/network` | router, internet, DNS and connections per program |
| `internal/events`, `internal/eventlog`, `internal/deep` | entries that become issues, the whole Event Log, Deep scan |
| `internal/diagnose`, `internal/slow` | facts, possible causes and steps; overload and freezes |
| `internal/inventory` | system snapshots and comparing them |
| `internal/optimize`, `internal/tune`, `internal/boost`, `internal/maintain`, `internal/process` | storage and startup, settings with undo, Game boost, system tools, processes |
| `internal/apps`, `internal/fresh` | programs through package managers, profile and restoring after a format |
| `internal/cooling`, `internal/disks`, `internal/stress` | fans and pump, SMART and speed, stability test |
| `internal/trace`, `internal/frames`, `internal/etw` | recording a freeze and counting frames |
| `internal/setup`, `internal/update` | installing, removing and signed updates |
| `internal/language` | Polish and German dictionaries |
| `internal/box`, `internal/web`, `internal/shell`, `internal/settings` | background recording, the local server and window (`ui`), desktop integration, settings |

## License

Copyright (C) 2026 djxxr

Blackbox is free software under the GNU GPL, version 3 or, at your option, any later version (`GPL-3.0-or-later`). You may use, change and share it. If you pass it on, also modified,
share the code under the same license. It comes with no warranty. The full text is in [LICENSE](LICENSE).

The PawnIO modules (`internal/pawn/modules`) are under the GNU LGPL 2.1 or later, and the board table (`internal/probe/boards.txt`) comes from LibreHardwareMonitor under the
Mozilla Public License 2.0. The PawnIO driver itself isn't part of Blackbox.
