---
gitpr: major
gitpr-docs: patch
---

Name the checksum file of each release `SHA256SUMS`, as the release chain writes it, in place of GoReleaser's `checksums.txt`. The file keeps its layout, `<sha256>  <archive name>` on each line, and the installation page names both files. A script that downloads `checksums.txt` from the latest release must download `SHA256SUMS` instead.
