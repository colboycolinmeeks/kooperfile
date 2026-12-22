# Recommendations: Kooper File 1.1.0

App review of 2026-12-22, at commit `4bb3854` on branch `b1-1`.

**Stack:** Go 1.24+ / tcell v2, a pure-Go single-binary terminal file manager
for macOS, Linux, Windows and FreeBSD. About 14k lines, no CI config.

**Perspectives:** Architecture, Performance, Security, UI & UX, Features. SEO
does not apply: there are no web pages.

**Baseline:** existing tests pass under `-race`, staticcheck is clean, and
`go vet` passes for macOS, Linux, Windows and FreeBSD.

**How to read this file**

- Numbers are stable IDs within each section (e.g. "Architecture #1"), not a
  priority order. Keep them when updating; tick items off rather than removing
  them.
- **Reproduced** means the behaviour was run in a throwaway copy of the repo.
  Everything else comes from reading the code.
- Line numbers refer to the commit above.
- Severity: **Critical** = data loss or unsafe, fix before the next release.
  **High** = significant impact. **Medium** = backlog. **Low** = polish.

## Top 3 priorities

1. **Architecture #1**: deleting a symlink on macOS can trash the wrong data.
2. **Architecture #2 and #3**: move to archive and mirror sync can each delete
   the only good copy.
3. **UI & UX #1**: click-to-confirm makes every other destructive mistake
   easier.

**Status, 2026-12-22:** every item is done, feature recommendations included.

## Architecture (correctness and data safety)

The layering is clean, but several file operations can lose data.

- [x] **1. [Critical] Deleting a symlink on macOS trashes the file it points to**
  - Where: `internal/trash/trash_darwin.go`
  - The script uses `POSIX file "…" as alias`, and `as alias` resolves links to
    their target (resolution confirmed; the delete itself was not run).
    Deleting a link to `~/Documents` would send Documents to the Trash and
    leave the link.
  - Fix: if `Lstat` reports a symlink, skip Finder and rename the link into
    `~/.Trash`.
  - **Done 2026-12-22 (1.1.0):** symlinks skip Finder and are moved into `~/.Trash` themselves, also from another disk. Nothing already in the Trash is replaced.

- [x] **2. [Critical] "Move to archive" deletes files it never packed**
  - Where: `internal/ui/archives.go:217`, `internal/archive/more.go:48`
  - `Collect` keeps only regular files, then the originals are removed whole.
    Reproduced: symlinks and empty folders were left out of the pack list.
  - Fix: store links and empty folders, or refuse to delete the originals if
    anything was skipped.
  - **Done 2026-12-22 (1.1.0):** symlinks and empty folders are stored and restored. Originals are kept, with a message, if something in them could not be stored, if the archive is inside them, or if an external archiver other than 7-Zip or rar packed a folder or link.

- [x] **3. [Critical] Mirror sync treats unreadable source folders as missing**
  - Where: `internal/ui/compare.go:239`
  - `scanTree` ignores errors. Reproduced: an unreadable source folder produced
    a pre-ticked delete of the good copy. The review screen and the Trash (if
    enabled) are the only safety nets.
  - Fix: collect scan errors, show them, and disable deletions if there are any.
  - **Done 2026-12-22 (1.1.0):** unreadable items are reported and left out, and mirror deletes nothing when there are any.

- [x] **4. [High] Copying a folder into a symlink to itself recurses**
  - Where: `internal/fsys/ops.go:19`
  - `Inside` only compares path text. Reproduced: copy and move each nested
    about 469 levels before failing with "file name too long".
  - Fix: resolve both paths with `EvalSymlinks` first.
  - **Done 2026-12-22 (1.1.0):** `IntoItself` and `InsideDir` follow links and compare the real folders; copy, move and synchronize use them.

- [x] **5. [High] Case-only renames can overwrite a file on Linux**
  - Where: `internal/fsys/ops.go:191`, `internal/ui/rename.go:177`
  - `a.txt` → `A.txt` skips the "already exists" check even when they are two
    different files on a case-sensitive file system.
  - Fix: use `os.SameFile` instead of `EqualFold`.
  - **Done 2026-12-22 (1.1.0):** both checks compare the actual files. Tested on a case-sensitive disk image as well as a normal Mac disk.

- [x] **6. [High] Two-way sync misses real differences**
  - Where: `internal/ui/compare.go:296`
  - Reproduced: files with matching times but different sizes gave zero steps,
    so the app says "The folders are already the same."
  - Fix: list these as conflicts, unticked.
  - **Done 2026-12-22 (1.1.0):** same date but different size or content is an unticked conflict; ←/→ picks which copy to make.

- [x] **7. [High] Copies drop extended attributes**
  - Where: `copyFileP`, `internal/fsys/ops.go:113`
  - Reproduced: a custom attribute was lost. Finder tags are stored this way,
    and a cross-disk move then deletes the original.
  - Fix: copy xattrs, and call `Sync()` on the copy before removing the source.
  - **Done 2026-12-22 (1.1.0):** files and new folders keep their xattrs, and moves between disks sync before deleting the source. Windows alternate data streams are still not copied.

- [x] **8. [Medium] Some outputs overwrite without asking**
  - Where: `splitFile` and `createChecksums` (`internal/ui/filetools.go`),
    `makeFileList` (`internal/ui/folder.go`), F5 in `browseArchive`
    (`internal/ui/archives.go`)
  - Cancelling a split also deletes the parts it overwrote.
  - "Each file/folder in a separate archive" silently drops one of `a.txt` and
    `a.md`, since both become `a.zip`.
  - Fix: check for existing targets and name collisions before starting.
  - **Done 2026-12-22 (1.1.0):** all of these ask first, as does saving a selection to a file. Split parts are written under temporary names, so a canceled split replaces nothing. Colliding names become `a.txt.zip` and `a.md.zip`.

- [x] **9. [Medium] Comments are fragile**
  - Where: `internal/comments/comments.go`, `restoreSettings` in
    `internal/ui/cmdline.go`
  - A corrupt file loads as empty, and the next save overwrites it.
  - Restored comments are overwritten if a comment changes before restarting.
  - Renaming a folder orphans the comments on files inside it.
  - Fix: write atomically, keep a corrupt file as a backup, reload after a
    restore, and move comments by path prefix.
  - **Done 2026-12-22 (1.1.0):** atomic saves, damaged files set aside as `comments.json.damaged-N`, restore takes effect at once, and comments follow (or are deleted with) a folder's contents.

- [x] **10. [Medium] No CI, and the trash code is untested on macOS and Windows**
  - The only trash test is excluded from both platforms.
  - Fix: add a GitHub Actions matrix running `make check`.
  - **Done 2026-12-22 (1.1.0):** `.github/workflows/ci.yml` runs `make check` on Linux, macOS and Windows, and there are trash tests for all three. **The workflow has not run yet**: Linux and Windows tests are only known to compile until it is pushed.

- [x] **11. [Low] Cleanup**
  - `fsys.Move`, `archive.CreateZip`, `archive.Update` and `archive.Test` have
    no callers in the app (see Features #4 before removing the last two).
  - `test.txt` looks committed by accident.
  - `--mono` or `NO_COLOR` becomes permanent on the next settings save
    (`internal/ui/app.go:122`).
  - **Done 2026-12-22 (1.1.0):** removed `fsys.Move`, `archive.CreateZip` and `test.txt`; options are no longer saved. `archive.Update` and `archive.Test` stay for Features #4.

## Performance

Fine for everyday folders, but some work blocks the UI.

- [x] **1. [High] Named pipes hang the app**
  - Where: `internal/fsys/ops.go`, `internal/ui/quickview.go`,
    `internal/ui/viewer.go`
  - Reproduced: copying a FIFO blocks, and cancel has no effect. Quick view and
    F3 also open files without a type check, on the UI thread.
  - Fix: reject anything that isn't a regular file before opening it.
  - **Done 2026-12-22 (1.1.0):** copying, viewing, quick view, search, checksums,
    compare and archives refuse pipes, sockets and devices, also through a
    link. The rest of a copied folder is still copied.

- [x] **2. [High] Quick view decompresses whole archives on the UI thread**
  - Where: `internal/ui/quickview.go`
  - Moving the cursor onto a large `.tar.gz` freezes the screen until it has
    been read.
  - Fix: load previews in the background and stop once the panel is full.
  - **Done 2026-12-22 (1.1.0):** previews are made in the background and dropped when
    the cursor moves on; a tar is read only as far as the panel shows.

- [x] **3. [Medium] Copies don't use fast paths**
  - Fix: try `clonefile` on APFS and `copy_file_range` on Linux, then fall back
    to the current loop.
  - **Done 2026-12-22 (1.1.0):** both, with the loop as fallback. Moves between disks
    still write and sync in full. The Linux path has not been run on Linux yet.

- [x] **4. [Medium] macOS trash starts one `osascript` per item**
  - Startup alone took about 0.1s each, so 500 files cost about 50 seconds.
  - Fix: send items to Finder in batches.
  - **Done 2026-12-22 (1.1.0):** 100 at a time; what a failed batch leaves is retried
    one by one, and links still never go to Finder. Tested with a stand-in for
    Finder, not the real one.

## Security

Good overall. Shell quoting is careful, archive extraction blocks path
traversal and links, and control characters are not sent raw to the terminal.

- [x] **1. [Medium] Copies may lose macOS's quarantine flag**
  - It is an extended attribute, so Architecture #7 probably strips it, which
    would let a copied download skip Gatekeeper. Not tested for this flag
    specifically.
  - Fix: covered by Architecture #7; include this flag in its test.
  - **Done 2026-12-22 (1.1.0):** fixed by Architecture #7; its test checks this
    flag.

- [x] **2. [Low] Extraction has no size limit**
  - A zip bomb can fill the disk, and unpacking can't be cancelled.
  - Fix: warn when the unpacked size exceeds the free space, and support cancel
    (UI & UX #2).
  - **Done 2026-12-22 (1.1.0):** unpacking asks first (Enter = no) if the
    files would not fit, or if over 1 GB unpacks from an archive under 1% of
    that size. It never writes more than the archive declares, Esc cancels it,
    and a stopped unpack leaves existing files alone. External archivers (7z,
    rar...) are not covered.

- [x] **3. [Low] Go 1.27.4 has a known JSON memory issue (GO-2026-7038)**
  - The exposure is only the app's own config files.
  - Fix: build releases with Go 1.27.5 or newer.
  - **Done 2026-12-22 (1.1.0):** `go.mod` pins toolchain go1.27.5, and
    govulncheck reports nothing. `make vuln` runs it, and so does CI.

## UI & UX

Consistent and discoverable, but confirmations are too easy to accept.

- [x] **1. [High] Clicking anywhere answers "yes"**
  - Where: `lineAsk`, `internal/ui/dialog.go:63`
  - This includes overwrite prompts, deleting from archives, and trashing
    search results. Enter also defaults to yes.
  - Fix: ignore clicks outside a button, and default destructive prompts to No.
  - **Done 2026-12-22 (1.1.0):** only the choices themselves can be clicked. Enter means
    No when something would be replaced or deleted; harmless questions (create
    a folder, print, save settings, cancel a job) still default to Yes.

- [x] **2. [High] Cancel often does nothing**
  - Pack, unpack, folder sizes, and folder copies during sync never check for
    it, though the README says Esc cancels long jobs.
  - Fix: pass `t.Canceled` through, as `CopyFile` already does.
  - **Done 2026-12-22 (1.1.0):** Esc cancels packing, unpacking, archive deletes, permanent
    deletes, folder sizes, properties and synchronize. A canceled pack deletes
    no originals and leaves an existing archive alone. External archivers are
    not covered.

- [x] **3. [Medium] Errors are cut off**
  - Where: `errorBox`, `internal/ui/dialog.go:80`
  - Everything is squeezed onto two lines, so long paths hide the reason.
  - Fix: use a scrollable list.
  - **Done 2026-12-22 (1.1.0):** several errors, or one too long for the line, open in a
    list that wraps and scrolls. A short one still shows on the bottom line.

- [x] **4. [Medium] Low contrast in key places**
  - Where: `internal/ui/theme.go`
  - By calculation, white-on-cyan prompts and errors are about 2.9:1, and the
    red panel's titles about 2.5:1. The usual minimum is 4.5:1.
  - Fix: black on cyan is about 7:1 and still fits the DOS look.
  - **Done 2026-12-22 (1.1.0):** all text in the classic colours is at least 4.5:1, and a
    test checks it. Frames and disabled menu items are exempt.

## Feature recommendations

- [x] **1. [High] Undo for rename and move.** The app already records the from/to
  pairs. Multi rename benefits most.
  - **Done 2026-12-22 (1.1.0):** Ctrl+Z, for the last 20 renames and moves of the
    session. It never overwrites. Deletes are not covered, and files a move
    replaced cannot come back.
- [x] **2. [Medium] Unix permissions editor.** Only read-only can be changed today.
  - **Done 2026-12-22 (1.1.0):** Alt+P, with chmod's notation or a choice per class,
    and optionally subfolders. Off on Windows.
- [x] **3. [Medium] Saved history.** Commands, folders and searches are forgotten on
  exit.
  - **Done 2026-12-22 (1.1.0):** `history.json`, readable only by the user, with a
    setting to turn it off and Tools > Clear history.
- [x] **4. [Medium] Test and update archives.** The backend exists (Architecture #11)
  and only needs menu entries.
  - **Done 2026-12-22 (1.1.0):** both in the File menu, and through the external
    archivers where these can. Test now also checks the gzip checksum, which it
    missed before.
- [x] **5. [Low] Browse archives as folders in a panel.** A larger job, but the
  biggest gap from FreeCommander.
  - **Done 2026-12-22 (1.1.0):** view, copy out, copy in and delete. Moving in or out,
    archives within archives, and 7z/rar as folders are not supported.
