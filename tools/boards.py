#!/usr/bin/env python3
"""Makes internal/probe/boards.txt from the board descriptions in LibreHardwareMonitor (MPL-2.0).

Usage: tools/boards.py PATH_TO_LibreHardwareMonitor > internal/probe/boards.txt
"""
import re
import sys
from pathlib import Path

source = Path(sys.argv[1]) / "LibreHardwareMonitorLib/Hardware/Motherboard"
names = {}
waiting = []
for line in (source / "Identification.cs").read_text(encoding="utf-8-sig").splitlines():
    if match := re.search(r'name\.Equals\("([^"]+)"', line):
        waiting.append(match[1])
    elif match := re.search(r"return Model\.(\w+);", line):
        names.setdefault(match[1], []).extend(waiting)
        waiting = []
    elif "return" in line:
        waiting = []

lines = (source / "SuperIOHardware.cs").read_text(encoding="utf-8-sig").splitlines()
groups, inside, models, rows, depth = [], False, [], [], None
for line in lines:
    if match := re.match(r"    private static void (\w+)", line):
        inside = match[1] in ("GetIteConfigurationsB", "GetNuvotonConfigurationD")
        models, rows, depth = [], [], None
    if not inside:
        continue
    indent = len(line) - len(line.lstrip())
    if match := re.match(r"\s*case Model\.(\w+)( when .*)?:", line):
        if rows:
            models, rows = [], []
        if not match[2]:
            models.append(match[1])
        depth = indent + 4
    elif re.match(r"\s*(default:|case Manufacturer)", line):
        models, rows, depth = [], [], None
    elif depth and indent == depth and line.strip() == "break;":
        if models and rows:
            groups.append((models, rows))
        models, rows, depth = [], [], None
    elif depth and indent == depth and models:
        if match := re.match(r'\s*([vtf])\.Add\(new \w+\("([^"]+)", (\d+)(?:, (.*?))?\)\);', line):
            kind, name, index, rest = match.groups()
            if rest and "true" in rest or re.match(r"(Voltage|Temperature|Fan) #\d+$", name):
                continue
            scale = {"ri": 0.0, "rf": 1.0, "vf": 0.0}
            for place, value in enumerate(rest.split(",") if rest else []):
                key, _, amount = value.rpartition(":")
                scale[key.strip() or ("ri", "rf", "vf")[place]] = float(amount.strip().rstrip("Ff"))
            if scale["vf"]:
                continue  # an offset exists only on old boards, and misleads when used wrongly
            factor = 1 + scale["ri"] / scale["rf"]
            rows.append(f"{kind} {index} {factor:.6g} {name}" if kind == "v" else f"{kind} {index} {name}")

print("# Made by tools/boards.py from LibreHardwareMonitor, https://github.com/LibreHardwareMonitor/LibreHardwareMonitor")
print("# Licencja tego pliku: Mozilla Public License 2.0, http://mozilla.org/MPL/2.0/")
print("# = board names; v number multiplier name; t number name; f number name")
for models, rows in groups:
    boards = sorted({name for model in models for name in names.get(model, [])})
    if boards:
        print("= " + " | ".join(boards))
        print("\n".join(rows))
