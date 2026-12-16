#!/usr/bin/env python3
"""Write the executable, changelog, README and dependency license to a gitpr archive.

Keep the archive names and the relative order of the original entries from the 0.4.2 GoReleaser archives so Homebrew formula URLs and users' scripts keep working.

Every entry uses SOURCE_DATE_EPOCH as its time and has no owner.
"""
import argparse
import gzip
import os
import stat
import sys
import tarfile
import time
import zipfile


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--binary", required=True)
    parser.add_argument("--format", required=True, choices=["tar.gz", "zip"])
    parser.add_argument("--output", required=True)
    args = parser.parse_args()
    epoch = int(os.environ["SOURCE_DATE_EPOCH"])
    executable = os.path.basename(args.binary)
    entries = [
        ("CHANGELOG.md", "CHANGELOG.md", 0o644),
        ("LICENSES/bitset-BSD-3-Clause.txt", "LICENSES/bitset-BSD-3-Clause.txt", 0o644),
        ("README.md", "README.md", 0o644),
        (executable, args.binary, 0o755),
    ]
    for _, source, _ in entries:
        if not os.path.isfile(source):
            print(f"::error::{source} is not a file.", file=sys.stderr)
            return 1
    if args.format == "tar.gz":
        with open(args.output, "wb") as raw:
            with gzip.GzipFile(filename="", mode="wb", fileobj=raw, mtime=epoch) as compressed:
                with tarfile.open(fileobj=compressed, mode="w", format=tarfile.PAX_FORMAT) as archive:
                    for name, source, mode in entries:
                        info = tarfile.TarInfo(name)
                        info.size = os.path.getsize(source)
                        info.mtime = epoch
                        info.mode = mode
                        with open(source, "rb") as handle:
                            archive.addfile(info, handle)
    else:
        with zipfile.ZipFile(args.output, "w", zipfile.ZIP_DEFLATED) as archive:
            for name, source, mode in entries:
                info = zipfile.ZipInfo(name, date_time=time.gmtime(epoch)[:6])
                info.compress_type = zipfile.ZIP_DEFLATED
                info.external_attr = (stat.S_IFREG | mode) << 16
                with open(source, "rb") as handle:
                    archive.writestr(info, handle.read())
    return 0


if __name__ == "__main__":
    sys.exit(main())
