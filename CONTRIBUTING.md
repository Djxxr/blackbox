# Contributing

You only need the Go version from `go.mod`. Before sending a change:

    gofmt -l .
    go vet ./... && GOOS=windows go vet ./...
    go test ./...

Tests in `_windows_test.go` run only on Windows or Wine.

## Where things are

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
| `internal/trace`, `internal/watch`, `internal/frames`, `internal/etw` | recording a freeze, catching freezes in the background, counting frames |
| `internal/boots` | how long starts take and since when they are slower |
| `internal/drivers` | going back to the previous driver |
| `internal/phone` | an Android phone over a cable, read-only |
| `internal/dbus` | a small D-Bus client for the Linux tray icon |
| `internal/setup`, `internal/update` | installing, removing and signed updates |
| `internal/language` | Polish and German dictionaries |
| `internal/box`, `internal/web`, `internal/shell`, `internal/settings` | background recording, the local server and window (`ui`), desktop integration, settings |

## Rules

- **No external libraries.** Anyone can check the whole code, and building needs no network.
- **Fact or lead.** `Facts` holds only what the system recorded or Blackbox measured. Every “probably because” goes to `Causes` with a strength and a reason. If nothing points anywhere, say so.
- **We change nothing by ourselves.** Every change is one human click. It can be undone, or it asks for confirmation and shows the size.
- **The administrator does only what is on the list.** `internal/deep` only reads. `internal/tune` and `internal/maintain` accept names from a closed list, never commands or paths,
  and run tools by their full path from the system folder.
- **No placebo.** A new setting in `internal/tune` needs an honest effect, cost and way back. Nothing that weakens protection.
- **Not an antivirus.** No words about detecting malware or something being safe.
- **Little data.** A new field in the recording has to help explain issues and be listed in `PRIVACY.md`.
- **Nothing leaves the computer** without a clear click and a preview.
- **Language.** Everything in the code is in English. `internal/language/pl.json` and `de.json` hold the translation of every sentence, with `{}` where something is inserted and
  `few|many` where Polish needs two plural forms. `TestNothingMissing` lists what is missing. Names of tabs, files and programs go through `asIs()`, so they stay the same in every language.
- **Navigation.** A click goes deeper, “Back” returns to the same place, and `⋯` and the right button show what can be done. Every place you can enter has its own address and is an ordinary link.
- Orange in the window is only for issues. **Motion means something**: animations go through `ui/motion.js`, which turns them off when the system asks for it.

## A new kind of issue

1. In `internal/events` add a `Type` and recognize the entry on the given system, with a test on a real example.
2. In `internal/diagnose/rules.go` add a rule to `rules` and a function that fills in the description, facts, causes, steps and `Unknown`, that is what this data can't tell.
3. `TestEveryRuleExplainsItself` checks that the description is complete. Also add a test that the rule doesn't guess without evidence.

## A new Event Log description

Add a row to `internal/eventlog/catalog.go`: source, ID, title, meaning, step and how much to worry. Add only entries whose meaning you are sure of, preferably from documentation.
An unknown entry shows the original text, and that is fine.

## A new place to free in Storage

Add a `spare` to `internal/optimize/labels.go`. Only what the program will certainly make again belongs there: no settings, saves, logins or offline data. Also list the programs that have to be
closed first. `TestLabelsKnowWhoseItIs` makes sure neighbouring folders don't get on the list by accident.

## Sensors

We don't write kernel drivers. `internal/probe` knows only the `Hardware` interface, so a new chip can be added and checked on fake hardware. Tests make sure nothing is written except the register
selection and the unlock, and it has to stay that way. The service in `internal/helper` must not take any input from a standard account. `tools/boards.py` makes the board table.

## License and bug reports

Code you send is under the same license as the rest: `GPL-3.0-or-later`. In a bug report include the version from Settings, About, your system and, for a specific issue, the text from
“Prepare report”. Read it first. Don't attach the whole data folder.
