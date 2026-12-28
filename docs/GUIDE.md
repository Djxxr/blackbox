# Blackbox guide

How each part works, what it can't do and what it leaves alone. The short version is in the [README](../README.md).

- [Running it](#running-it)
- [What's inside](#whats-inside)
- [Facts and leads](#facts-and-leads)
- [Sensors](#sensors)
- [Cooling](#cooling)
- [Why it breaks](#why-it-breaks)
- [Disks](#disks)
- [Network or computer?](#network-or-computer)
- [Stability test](#stability-test)
- [Phone](#phone)
- [Deep scan](#deep-scan)
- [Optimize](#optimize)
- [Apps](#apps)
- [What Blackbox can change](#what-blackbox-can-change)
- [Usage](#usage)
- [Limits](#limits)
- [Terminal](#terminal)

## Running it

It works without installing, straight from the file. You can install it in **Settings, About** or with `blackbox install`. On a computer you keep it's worth doing:
the file goes to a place only an administrator can write to, so nobody can swap it, and Blackbox appears in the menu and on the list of programs.
Uninstall it in Windows Settings or with `blackbox uninstall`. That also removes its services, gives the fans back to the BIOS and asks about the recordings.

**Windows:** open `blackbox.exe`. It sits next to the clock: the left button opens the window, the right one a menu.
Windows may warn about an unknown publisher, because the file isn't signed with a paid certificate.

**Linux:** `chmod +x Blackbox.AppImage && ./Blackbox.AppImage`. `./Blackbox.AppImage menu` adds it to the program menu. The icon shows up in the tray of KDE, and
of GNOME with the AppIndicator extension.
Once installed, the command is called `blackbox-pc`, because `blackbox` is also a window manager.

**Updates.** If you agree to it in setup, Blackbox asks GitHub for the latest version number when you open it and once a day. When there is a new one, a window lists what changed. **Update now** downloads and
installs it, **Not now** stays quiet until Blackbox starts again or for a day, **Skip this version** waits for the next one, and **See the code** opens the exact difference between your version and the new one on
GitHub. During the update the window shows how far it is and then continues in the new version by itself. If you don't approve it in the system prompt, nothing changes.

Crashes from the last 30 days show up right away, because they come from the Event Log. Measurements exist only for the time Blackbox was running,
so it's worth turning on autostart.

At first it runs in **simple mode**: the menu has only the most important places, and “Show everything” reveals the rest. Nothing is turned off, and `Ctrl+K` finds everything.

## What's inside

- **Overview:** a live diagram of the computer. Data flows faster under load, fans turn in proportion to their real speed, and the CPU, GPU and disk glow from below the closer they get to their temperature limit. Parts where something happened are orange. The bar at the bottom takes the diagram back to a chosen day. **Replay** plays the minute or 10 minutes before an issue: play it, or drag along the line. After a sudden power-off the last few seconds may be missing. Click a part to open its page with charts from the last minute to the last week; `Esc` folds it back.
- **History:** **Issues** (crashes, Blue Screens, sudden power-offs, disk and hardware errors, repeats grouped) and **Timeline** (CPU, RAM, disk, GPU and network on one axis with events).
- **Hardware:** **Sensors** (temperatures, voltages, fans, battery), **Cooling** (fan and pump control), **Disks** (health with history, and speed), **Stability** (a test under load)
  and **Phone** (Android over a cable).
- **System:** what changed between two days, **Network** (network or computer?) and the whole **Event Log** with descriptions of known entries.
- **Apps:** installing, updating and removing programs, **Fresh install** (before and after a format), startup and running programs.
- **Optimize:** what is worth improving, why the computer is slow right now, settings and services with undo, Game boost, disk space and system repair tools.
- **Settings:** language, simple or full mode, the look (your own color, icons or names in the menu, the opening animation, motion, text size), notifications, how often to measure, history, and what Blackbox may read.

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
and what the kernel exposes on Linux.

Nuvoton chips from the NCT6779D and NCT679x family (many ASUS, MSI and ASRock boards) work on Windows too, but nobody has confirmed them on a real board yet. Blackbox says so and asks for a
separate approval before the first write. All the protection above works the same there. NCT668x chips and boards missing from the table are read-only. [FanControl](https://getfancontrol.com) supports more boards today.
If the whole computer hangs, the fans stay at their last speed until a restart, as in any program of this kind.

## Why it breaks

- **Catch a freeze** (Optimize, Slowdown) measures drivers and disks for 1, 5 or 15 minutes and names what was running during a hitch. On Windows it listens to kernel events (ETW), the
  same ones LatencyMon uses, so it needs an administrator. On Linux, PSI and a standard account are enough.
- **Catch freezes by itself** (the same place, off by default) listens all the time and writes something down only when the computer stands still for a quarter of a second or a disk doesn't
  answer for one and a half. The last seconds stay in memory and disappear when nothing happens. On Windows a small service, Blackbox Watch, does it, and Windows asks for approval once. It takes no
  commands and turns itself off if it uses more than 2% of one core. On Linux Blackbox does it itself. The result shows up in Issues.
- **Slower starts.** Apps, Startup shows how long each start took. When they get clearly longer, an issue says since when, what takes more time now and what changed just before. Blackbox itself measures from signing
  in until the processor and disks rest for 10 seconds, so it has to start with the system. The whole start is measured by the system: systemd shows it to everyone, Windows only to an administrator, so there it needs a
  Deep scan with “Boot log” or “Catch freezes by itself”. It takes at least four starts on each side, one bad day never counts, and Fast Startup is compared only with itself.
- **Previous driver.** When an issue started after a driver of the graphics card, network, sound or Bluetooth changed, its page has a button that goes back to the version Windows keeps. It is the same
  thing as “Roll Back Driver” in Device Manager. For the next days Blackbox checks whether the issue comes back and says so. Windows only.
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

## Phone

Reads an Android phone over a USB cable: which apps crashed or hung and why, how much of its capacity the battery still holds, temperature and free space. It needs `adb`, a small tool from Google, which
Blackbox can install through the package manager, and “USB debugging” turned on in the phone.

- The list of questions is closed and every one of them only reads. Nothing is installed on the phone and nothing is changed there.
- What the phone says stays in memory until you close Blackbox.
- `adb` runs only while the page is in use. Blackbox doesn't end one that was already running.
- Phones differ in what they tell. What is missing is listed as missing. iPhones don't share this data over a cable.

Turn USB debugging off afterwards. Some banking apps don't start while it is on.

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
- the previous version of a graphics, network, sound or Bluetooth driver (with approval, and you can install the newer one again),
- Maintenance tasks and the sensor driver (with approval in the system prompt).

It doesn't install or update other drivers and doesn't touch Windows protection or the BIOS. For issues it suggests steps but repairs nothing by itself.

## Usage

About 0.1-0.2% of one core and a dozen or so MB of RAM in the background. Eco mode measures every 5 seconds instead of 2. The browser draws the window, so while it is open it costs as
much as one tab.

## Limits

- After a sudden power-off the system doesn't record the reason. Blackbox shows the last measurements but can't establish the cause.
- A minidump shows where the error occurred, not always who is to blame.
- On Linux it needs systemd (`journalctl`), and sees program crashes when `systemd-coredump` is running. A sudden power-off is recognized by a journal
  that ends without a shutdown. Hung windows aren't recorded there, only programs the kernel itself reports as stuck.
- On Linux a standard account may not see the whole journal. Adding it to the `systemd-journal` group helps.
- Board sensors can be badly scaled. A voltage outside the range is a reason to check it in the BIOS, not proof.
- What was and wasn't checked on real hardware is listed in [PROGRESS.md](../PROGRESS.md).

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
