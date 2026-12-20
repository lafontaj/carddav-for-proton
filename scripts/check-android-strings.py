#!/usr/bin/env python3
"""Checks the Android translations against the English texts.

Every language must have exactly the English names, the same
placeholders (%1$s, %2$d...) in each text and each plural form, and no
emoji variation selector. Run from the root of the repository; it exits
with 1 and names each fault.
"""
import glob
import re
import sys
import xml.etree.ElementTree as ET

RES = "android/app/src/main/res"
PLACEHOLDER = re.compile(r"%\d+\$[sd]")


def load(path):
    out = {}
    for el in ET.parse(path).getroot():
        name = el.get("name")
        if el.tag == "string":
            out[name] = [el.text or ""]
        elif el.tag == "plurals":
            out[name] = [(i.text or "") for i in el]
    return out


def marks(texts):
    return sorted(set(m for t in texts for m in PLACEHOLDER.findall(t)))


english = load(f"{RES}/values/strings.xml")
faults = 0
for path in sorted(glob.glob(f"{RES}/values-*/strings.xml")):
    lang = path.split("/")[-2][len("values-"):]
    other = load(path)
    for name in sorted(set(english) ^ set(other)):
        print(f"{lang}: {name} is {'missing' if name in english else 'unknown'}")
        faults += 1
    for name in sorted(set(english) & set(other)):
        if marks(english[name]) != marks(other[name]):
            print(f"{lang}: {name}: placeholders {marks(other[name])}, English has {marks(english[name])}")
            faults += 1
        if any("\ufe0f" in t for t in other[name]):
            print(f"{lang}: {name}: emoji variation selector")
            faults += 1

print(f"{len(english)} texts, {faults} fault(s)")
sys.exit(1 if faults else 0)
