# What Blackbox knows and where it keeps it

Everything is in one folder on your computer: `%LOCALAPPDATA%\Blackbox` on Windows, `~/.local/share/blackbox` on Linux.

| File | Content | How long |
|---|---|---|
| `samples/` | every 2 or 5 seconds: CPU, RAM, disk, GPU and network usage, the name of the program in the foreground and of those using the most. Every 10 or 30 seconds: temperatures, voltages, fans, power draw and battery | 7, 30 or 90 days, 30 by default (usually under 200 MB) |
| `snapshots/` | programs, drivers, autostart, services, tasks, ports, settings and hardware, every 15 minutes, only if something changed | 120 days |
| `events.json` | Event Log entries about crashes, errors, boots and updates | 120 days |
| `deep.json` | the last Deep scan result | until the next one |
| `stability.json` | the last 12 stability test results | until newer tests |
| `settings.json` | your settings | until changed |
| `tuning.json` | settings changed in Tuning and their previous values, needed for undo | last 300 changes |
| `boost.json` | chosen games and programs, and what to restore after a game | until changed |
| `games.json` | game file name, hours played, FPS and moments of stutters | 60 days |
| `freeze.json` | names of drivers, disks and programs that waited for them, and times. No file names | until the next recording |
| `caught.json` | freezes caught by themselves: the time, how long, and the names of drivers, disks or programs working then | 90 days |
| `boots.json` | starts of the computer: when, how long they took and the names of the programs, services and drivers that took the most | 400 days |
| `rollback.json` | drivers taken back to the previous version and when, needed to say whether it helped | until you clear the note or the history |
| `scans.json` | paths and sizes of folders of 100 MB or more, to show what has grown | until later scans |
| `disks.json` | disk model, size and SMART numbers, without the serial number | history |
| `maintenance.json` | the last result of each Maintenance task | until the next one |
| `log.txt` | errors of Blackbox itself | up to 1 MB and one older copy |
| `instance.json` | the port and password the window uses to reach Blackbox | while it runs |
| `window/` | a browser profile used only by the Blackbox window | until removed |

Commands from autostart, services and tasks, and crash entries, can contain paths, and paths can contain your user name.
Reading the Event Log, sensors, the list of programs and the foreground program can be turned off in Settings, Access.
System, Event Log reads warnings and errors from the whole log but keeps them only in memory.

## What it doesn't record

Window titles, visited websites, keystrokes, the screen, passwords or file contents. Disk scans and duplicates keep file names only in memory.

A Fresh install profile is made only when you ask and only where you point. It holds program names, settings, the computer name and files from the chosen folders.
It isn't encrypted, so treat it like your other files.

## Permissions

A standard account, no administrator. Deep scan, computer-wide settings in Tuning and Maintenance ask the system for administrator rights every time. A separate process then does one job from a
closed list, returns the result over a local connection with a one-time token and exits. Blackbox doesn't see your password.

If you install it, the Blackbox Cooling service keeps curves, fan names and the list of games with a profile in `Program Files\Blackbox\cooling.json` (Linux: `/var/lib/blackbox-cooling`), and
the identifier of the account that turned it on. Removing the service removes this data too.

If you install it, the Blackbox Sensors service runs as administrator and reads only processor and sensor chip registers and disk SMART. Apart from its own file in Program Files and the key
`HKLM\SOFTWARE\Blackbox` it writes nothing. Remove it in Settings, Sensors.

If you turn on “Catch freezes by itself” on Windows, the Blackbox Watch service keeps the last freezes, up to 200 from 60 days, in `Program Files\Blackbox\freezes.json`, together with how long the last 100 starts of Windows took and what slowed them down. Turning it off removes the file.

What Blackbox reads from an Android phone is never saved. It stays in memory until you close Blackbox or click “Forget it now”.

## Network

Recordings are never sent anywhere. Only four things reach the internet, all of them only when you turn them on or click:

- **Network checks**, off by default. Every 5 seconds (15 in Eco mode) empty pings to the router, 1.1.1.1 (Cloudflare) and 8.8.8.8 (Google), and if they don't come back, a connection attempt to
  these addresses on port 443. Every 30 seconds a question to your DNS for `example.com`. They carry nothing about you, but as with any connection your IP address is visible.
- **Apps**: the system's package manager (`winget`, `pacman`, `apt`, `dnf`, Flatpak) talks to its own servers. It gets package names and what you type in the search.
- **New versions of Blackbox**, off until you agree. When you open the window, once a day and on a click it downloads one file with the latest version number from GitHub. It doesn't send its own version or anything about the
  computer, but GitHub sees the IP address. The program itself is downloaded only after a click. A build without a release address connects nowhere.
- **“Install driver”** and **“Install adb”**: the package manager downloads PawnIO or Google's adb.

The window uses the address `127.0.0.1`, unreachable from other computers, and needs a one-time ticket. Chrome, Edge or Brave draws it, and the browser may contact its maker independently of Blackbox.
On Windows, Blackbox also asks `127.0.0.1:8085`, which is LibreHardwareMonitor on the same computer. You can turn it off in Settings, Sensors.

## A report for someone

“Prepare report” puts together a text about one issue and shows all of it. Blackbox hides the user and computer name, but it can't recognize other private things, so read it before sending.
The text goes to the clipboard only when you click “Copy”.

## Deleting

A button in Settings, Recording deletes the history. To remove everything, uninstall Blackbox and choose to delete the recordings too.
