"""Packs the game data the server needs into gamedata/gamedata.zip.

usage: build.py <BedrockData> <BedrockBlockUpgradeSchema> <BedrockItemUpgradeSchema> <out.zip>
"""
import json, os, sys, zipfile

data, blocks, items, out = sys.argv[1:5]
SKIP_FILES = {"composer.json", "enums.py", "README.md", "LICENSE", "biome_definitions_full.nbt",
              "nbt_upgrade_schema_schema.json", "id_meta_upgrade_schema_schema.json"}


def add(z, base, prefix):
    for root, dirs, files in os.walk(base):
        dirs[:] = sorted(d for d in dirs if not d.startswith(".") and d != "enums")
        for f in sorted(files):
            if f in SKIP_FILES or f.startswith(".") or f.startswith("r12_to_current"):
                continue
            p = os.path.join(root, f)
            raw = open(p, "rb").read()
            if f.endswith(".json"):
                raw = json.dumps(json.loads(raw), separators=(",", ":"), ensure_ascii=False).encode()
            name = prefix + os.path.relpath(p, base).replace(os.sep, "/")
            # A fixed date keeps the archive identical when nothing changed.
            z.writestr(zipfile.ZipInfo(name, (2020, 1, 1, 0, 0, 0)), raw, zipfile.ZIP_DEFLATED, 9)


with zipfile.ZipFile(out + ".tmp", "w") as z:
    add(z, data, "")
    add(z, blocks, "block_upgrade/")
    add(z, items, "item_upgrade/")
os.replace(out + ".tmp", out)
print(os.path.getsize(out) // 1024, "KB,", len(zipfile.ZipFile(out).namelist()), "files")
