<p align="center">
  <img src="assets/icon.svg" width="140" alt="Blackbox logo">
</p>
<h1 align="center">Blackbox</h1>
<p align="center">
  Find out why your PC crashed, froze or slowed down. And look after it in one app.<br>
  Windows and Linux. English, Polish and German.
</p>
<p align="center">
  <a href="https://github.com/Djxxr/blackbox/raw/download/blackbox.exe"><b>Download for Windows</b></a>
  &nbsp;|&nbsp;
  <a href="https://github.com/Djxxr/blackbox/raw/download/blackbox"><b>Download for Linux</b></a>
  &nbsp;|&nbsp;
  <a href="docs/GUIDE.md">Guide</a>
</p>
<p align="center">
  <a href="https://github.com/Djxxr/blackbox/actions/workflows/tests.yml"><img src="https://github.com/Djxxr/blackbox/actions/workflows/tests.yml/badge.svg" alt="Tests"></a>
</p>

<img src="docs/screenshots/blackbox.gif" alt="A live diagram of the computer. The CPU grows into its own page with a chart, then the minute before a Blue Screen is replayed until the recording breaks off, and the explanation opens.">

Blackbox records what your computer is doing, reads the system log and tells you in plain words what happened. It also replaces a pile of small tools:
sensors, fan control, disk health, an FPS counter, a program installer and a disk cleaner.

One file. No account, no ads, and it goes online only for things you turn on or click.

## What it does

**Explains crashes.** Blue Screens, sudden power-offs, crashed programs and freezes, with facts and possible causes kept apart. It never pretends to be certain. When an issue started after a driver update, you can go back to the previous driver right there.

<img src="docs/screenshots/issue.png" alt="A crash explained: what is certain and what may have caused it">

**Shows the moment it happened.** CPU, RAM, disk, GPU and network on one timeline, together with what was running.

<img src="docs/screenshots/timeline.png" alt="Timeline: usage around the moment of a crash">

**Replays the last minute.** Click Replay on a crash and the diagram plays what was recorded before it: load, temperatures, fans and programs, until the recording breaks off.

<img src="docs/screenshots/replay.png" alt="Replay: the diagram 15 seconds before a Blue Screen, with the line of the last minute below">

**Controls fans and the pump.** Draw a curve or move one slider. Off until you click Enable. If anything goes wrong, the BIOS takes over again.

<img src="docs/screenshots/cooling.png" alt="Cooling: airflow diagram and a fan curve">

**Looks like your computer.** Fans on the diagram turn at their real speed and parts glow as they warm up. Pick your own color in Settings, Look.

<table>
  <tr>
    <td width="50%"><img src="docs/screenshots/games.png" alt="FPS, 1% low and stutters"></td>
    <td width="50%"><img src="docs/screenshots/disks.png" alt="Disk health with history"></td>
  </tr>
  <tr>
    <td><b>Measures games.</b> Average FPS, 1% low and what was going on during stutters. No overlay, and nothing goes into the game.</td>
    <td><b>Watches disks.</b> Wear, errors and bad sectors with history, so you can see when something gets worse.</td>
  </tr>
  <tr>
    <td><img src="docs/screenshots/storage.png" alt="What takes up the disk, with every folder marked"></td>
    <td><img src="docs/screenshots/tuning.png" alt="System settings with descriptions"></td>
  </tr>
  <tr>
    <td><b>Frees up space.</b> Every folder says whose it is: system, program, your files or a cache. The system and installed programs can't be deleted from here, the rest goes to the bin.</td>
    <td><b>Tunes the system.</b> Each setting says what it does, how much it really gives and what you lose. Every change can be undone.</td>
  </tr>
</table>

Also inside:

- **Sensors:** temperatures, voltages, power draw and battery, live and from past days
- **Slow starts:** how long each start took, since when they got longer and what may be behind it
- **Apps:** install, update and remove programs, and find what they left behind
- **Fresh install:** save your programs and settings to one file before a format and put them back afterwards
- **Why is it slow:** what keeps the computer busy right now, and which driver or disk stands behind a freeze. It can also listen in the background and catch the next freeze by itself
- **Android over a cable:** app crashes, battery wear and free space of a phone. It only reads and installs nothing there
- **Network or computer:** which part of your connection is failing
- **Stability test:** CPU, RAM and GPU under load, with temperature limits

<sub>The screenshots show example data, not a real computer.</sub>

## Getting started

- **Windows:** Download [blackbox.exe](https://github.com/Djxxr/blackbox/raw/download/blackbox.exe) and open it. It sits next to the clock.
- **Linux:** Download [Blackbox.AppImage](https://github.com/Djxxr/blackbox/raw/download/Blackbox.AppImage), allow it to run (`chmod +x Blackbox.AppImage`) and open it. Without FUSE take the plain [blackbox](https://github.com/Djxxr/blackbox/raw/download/blackbox) file. Both need systemd.

Windows may warn about an unknown publisher, because the file isn't signed with a paid certificate. The window needs Chrome, Chromium, Edge or Brave.

It runs without installing. If you want to keep it, install it in **Settings, About**. When there is a new version, Blackbox asks: update, not now or skip it. You can read exactly what changed in the code first. Nothing gets downloaded without your click.

## Good to know

- **It isn't an antivirus.** Blackbox doesn't look for malware and doesn't replace your protection.
- **It changes nothing by itself.** Every change is your click. Settings can be undone, and what can't be undone asks first.
- **It's light.** About 0.1-0.2% of one CPU core and a dozen or so MB of RAM in the background.
- **On Windows, CPU and board sensors need a driver.** Blackbox offers PawnIO, which is free, signed and open source.
- **It's young.** Fan control works only on some boards, and not everything has been tried on real hardware yet. The honest list is in [PROGRESS.md](PROGRESS.md).

Read more: [Guide](docs/GUIDE.md) | [Privacy](PRIVACY.md) | [Security](SECURITY.md)

## Building

Pure Go, no external libraries:

    ./build.sh        # both files in dist
    go test ./...

Bug reports and changes are welcome. Start with [CONTRIBUTING.md](CONTRIBUTING.md).

## License

Copyright (C) 2026 djxxr

Blackbox is free software under the GNU GPL, version 3 or, at your option, any later version (`GPL-3.0-or-later`). You may use, change and share it. If you pass it on, also modified,
share the code under the same license. It comes with no warranty. The full text is in [LICENSE](LICENSE).

The PawnIO modules (`internal/pawn/modules`) are under the GNU LGPL 2.1 or later, and the board table (`internal/probe/boards.txt`) comes from LibreHardwareMonitor under the
Mozilla Public License 2.0. The PawnIO driver itself isn't part of Blackbox.
