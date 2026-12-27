# Security

Blackbox is sometimes an administrator, so this lists when, why and what limits it then.

This is not an antivirus. It doesn't look for malware and doesn't replace the protection of your system. It doesn't turn off Defender, Memory Integrity, SmartScreen, Secure Boot or UAC, and has no button for it.

## Processes

| Process | Rights | What it can do | When it runs |
| --- | --- | --- | --- |
| Blackbox in the background | standard account | measures, records, serves the window on `127.0.0.1` | all the time |
| `deep` | administrator | reads SMART, minidumps, the boot log | after a click, up to 3 minutes |
| `tune` | administrator | saves settings from a closed list | after a click, a moment |
| `maintain` | administrator | runs a task from a closed list | after a click |
| `trace` | administrator | listens to kernel events about drivers and disks | after a click, up to 15 minutes |
| `frames` | administrator | counts frames, or adds the account to “Performance Log Users” | after a click, until the game ends |
| `apps` | administrator | installs, updates and removes packages by name | after a click, only with “one approval for everything” and on Linux |
| `setup` | administrator | copies its own file to Program Files (Linux: `/usr/local`), adds the menu and program list entry, or removes them | after a click, a moment |
| `driver-back` | administrator | asks Windows to go back to the previous driver of one graphics, network, sound or Bluetooth device | after a click and a confirmation |
| Blackbox Cooling | service | reads sensors, changes fan speed on known boards | if you install it |
| `cooling-guard` | like the service | restores BIOS settings and ends the Cooling service if it goes silent | together with fan control |
| Blackbox Sensors | service | reads CPU and sensor chip registers | if you install it |
| Blackbox Watch | service, Windows | listens to kernel events about drivers and disks, reads the log of Windows starts, writes one file next to itself | if you turn on “Catch freezes by itself” |
| `adb` | standard account | reads an Android phone with questions from a closed list | while the Phone page is in use |

## Who could try what

**A page in the browser.** The window listens only on `127.0.0.1`, checks `Host` and `Origin`, lets in with a one-time ticket valid for a minute, then with an `HttpOnly`, `SameSite=Strict` cookie. The CSP allows only its own files.

**Another user of this computer.** The secret is in the account's folder with rights only for that account.

**A program running on the same account.** Blackbox doesn't and can't protect against it: such a program has the same rights as you. It does make sure that nobody gains more through Blackbox. Administrator processes:

- accept only names from a closed list, not commands or paths; a package name can't start with `-` or contain spaces,
- load DLLs only from `System32` and start with a clean environment (except `apps`, because installers need an ordinary one; `winget` is taken from the system package there, not from a path that could be swapped),
- write no files in the user's folder, but return the result over a local connection with a token for one job.

**The Cooling service** takes commands, so it is separate from Sensors, which takes none. It listens on a local pipe available only to the system, the administrator and the account that turned it on. It checks every setting
itself: the pump minimum, the temperature threshold and the range are in the service.

**The Watch service** takes no commands and has no port. It keeps two extra privileges: one to hear the kernel, and one that shows where drivers lie in memory. Everyone can read its file and only the
administrator can change it.

**Going back to the previous driver** accepts only a device that is connected and belongs to one of the four allowed kinds. The driver is the one Windows itself kept, never a file or an address from Blackbox. Disks and the
board are left out, because without them the system won't start.

**A connected phone.** Its answers are treated as text from a stranger: cut to 8 MB, shown only as text and never run. A serial number that doesn't look like one is refused.

**A planted `.blackbox` file.** It can't leave the account's folder or reach `.ssh`, autostart and similar places, and settings are accepted only from the program's list. Loading it changes nothing and shows a plan. It can still
hold a configuration you don't want, so open only your own files.

**A swapped update.** The release description has an ed25519 signature, and the public key is in the program. The administrator process itself checks the signature, the SHA-256 and that the version is newer, on the very content it is
about to save. Swapping the file between the download and the approval therefore achieves nothing. Only the publisher has the private key, and it isn't in the repository.

**The window after an update.** The old version leaves a one-time pass for the new one in the account's folder, next to its other secret, and the new version deletes it at once. It works once and for a minute, so the open
window can continue. The link to the code comes from the signed description and can lead only to the project page.

## Known limits

- `blackbox.exe` isn't signed with a certificate, so Windows shows “unknown publisher”.
- Any program on the same account can swap a file in Downloads or Documents. Installing Blackbox to Program Files fixes that.
- “One approval for everything” means every installer on the list runs as administrator, also one that wouldn't ask for it.
- A member of “Performance Log Users” can listen to performance events of the whole system from other programs too. Blackbox adds your account only after a separate click.

## Reporting a hole

Privately to the author, not in a public issue: use “Report a vulnerability” in the Security tab. Describe the steps and the version (`blackbox version`).
