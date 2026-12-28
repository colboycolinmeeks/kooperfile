# Kooper File (`kf`)

A twin-window ("stereo") file manager for the terminal. Its screen is the
1993 DOS program **Stereo Shell 4.10**: blue and red file windows, the shared
centre folder window, the classic colours, with a black-and-white scheme too.
Its commands, menus and keyboard shortcuts follow **FreeCommander XE**.

The current version is **1.1.0 "Easy Rename"**. Help → What's new lists
the changes in each version, and `kf --version` shows the build details.

```
╔══ Volume of / = Macintosh HD ══╦═══════════╗╔══ Volume of / = Macintosh HD ══╗
║ /Users/me/sts                  ║ Chg. Dir. ║║ /Users/me/zdir                 ║
╠════════════════════════════════╬═══════════╣╠════════════════════════════════╣
║ ASP_NOTE.TXT     1 KB√ 06-24-93║ ..        ║║                                ║
║ CHANGES .TXT    20 KB√ 06-24-93║ zdir      ║║                                ║
║ FILE_ID .DIZ    417 B· 06-24-93║           ║║                                ║
   ...
╠═════ sorted by: name/ext. ═════╬═══════════╣╠═════ sorted by: name/ext. ═════╣
║ 2/7 sel. 22 KB 1.3 TB free     ║        02 ║║ 00 files 1.3 TB free           ║
╚═══ 1,217  04:10 rw-r--r-- ═════╩ selected ═╝╚════════════════════════════════╝
  File  Edit  Folder  Favorites  View  Tools  Help        12/03/26  01:46:15 pm
1 HELP  2RENAME 3 VIEW  4 EDIT  5 COPY  6 MOVE  7NEWDIR 8DELETE 9DETAIL 0PANELS
```

Where a terminal forced a change (Stereo Shell's DOS features, FreeCommander's
Windows-only features, shortcuts a terminal cannot send), the code carries a
`DOS-COMPAT`, `WIN-COMPAT` or `TERM-COMPAT` note; `make dos-compat` lists them.

## Install

Download a binary for macOS, Linux, Windows or FreeBSD from
[Releases](https://github.com/colboycolinmeeks/kooperfile/releases), or with
Go 1.24 or newer:

```sh
go install github.com/colboycolinmeeks/kooperfile@latest
```

`go install` names the binary `kooperfile`; rename it to `kf` if you like, or
build from source with `make install`.

## Build

Needs Go 1.24 or newer. Pure Go, with no C toolchain needed.

```sh
make build        # bin/kf (debug)
make release      # bin/kf (stripped)
make run          # build and run
make test         # unit and headless UI tests
make check        # fmt-check, vet, staticcheck, tests
make dist         # cross-compile macOS / Linux / Windows / FreeBSD into dist/
make install      # copy to /usr/local/bin (PREFIX=... to change)
make deploy       # copy bin/kf to ~/git/bin
make snapshots    # HTML pictures of the screens in bin/snapshots/
make dos-compat   # list every DOS-, WIN- and TERM-COMPAT note in the code
make help         # all targets
```

## Run

```
kf [options] [left-dir] [right-dir]

  --mono          black and white (also when NO_COLOR is set)
  --ansi          use the terminal's 16 colours instead of exact VGA RGB
  --classic       80x25 page centred in the terminal
  --full          fill the whole terminal (default)
  --config FILE   settings file to use (default: $KF_CFG, else the config dir)
  --cwd-file F    write the active folder to F on exit
  --version       show the version, release and build information
```

### Leaving `kf` in the last folder

A program can't change its parent shell's directory, so add this to `~/.zshrc`
or `~/.bashrc`:

```sh
kfcd() {
  local f; f=$(mktemp) || return
  command kf --cwd-file "$f" "$@"
  [ -s "$f" ] && cd -- "$(cat "$f")"
  rm -f "$f"
}
```

## How it works

The centre window lists the sub-folders of whichever side is **hooked**
(active): its frame joins onto that side. The hooked side is the source of
every command, and the other side is the default target of copy, move, pack
and unpack.

**Esc** opens the menu bar on the cyan status line: File, Edit, Folder,
Favorites, View, Tools, Help. Every command is in a menu, with its shortcut
beside it. ←/→ move between the menus, letters choose. **Shift+F10** or the
right mouse button opens the context menu for the selection.

### Keys

| Key | Action |
|---|---|
| F1 / Shift+F1 | Help / view settings menu |
| F2 | Rename (with several items selected: multi rename) |
| F3 | View (an archive lists all its files; a folder shows its size) |
| F4 / Shift+F4 | Edit / create a file and edit it |
| F5 / Shift+F5 | Copy with dialog / copy at once to the other panel |
| F6 / Shift+F6 | Move with dialog / move at once |
| F7 / Shift+F7 | New folder (`a\|b` makes two, `a/b/c` nested) / tree |
| Del, F8 / Shift+Del / Shift+Ctrl+Del | Delete to the trash / permanently / wipe |
| F9 | File windows show dates → times → comments |
| F10 / F11 / F12 | One or two panels / fill the terminal or 80x25 / settings |
| Alt+F1 / Alt+F2 | Drive (place) menu for the left / right panel |
| Alt+F4, Alt+X | Exit |
| Alt+F5 / Alt+F6 | Pack / unpack |
| Alt+F7, Ctrl+F | Search (name, text, date, size, duplicates) |
| Alt+F9 / Ctrl+F9 | Size of all folders / of the selected folders |
| Ctrl+F3 … Ctrl+F6 | Sort by name, extension, date, size (again: reverse) |
| Ctrl+O | Sort menu: N, E, D or S (for Macs, where macOS keeps Ctrl+F3 … F6) |
| Space / Ins / Shift+↑↓ | Select and move down (Space on a folder also sizes it) |
| `+` / `-` / `*` / Ctrl+A | Select group / unselect group / invert / select all |
| Alt+`+` / Alt+`-` | Select / unselect files with the same extension |
| letters | Quick search: ↑/↓ next match, Space selects, Esc closes it |
| Ctrl+X / Ctrl+C / Ctrl+V | Cut / copy / paste files |
| Ctrl+Z | Undo the last rename or move |
| Alt+Ins / Shift+Alt+Ins / Ctrl+Alt+Ins | Copy paths / names / the folder as text |
| Enter | Open: folder, archive, checksum file (verify), program, or the file |
| Alt+Enter / Shift+Enter, Alt+A | Properties / attributes and timestamp |
| Alt+P | Unix permissions |
| Backspace, Ctrl+PgUp / Ctrl+Home | Up one level / root |
| Alt+← / Alt+→ / Alt+↓ | Back / forward / history |
| Alt+↑, Alt+F | Favorites |
| Alt+G | Go to folder (Tab completes) |
| Alt+Y / Ctrl+Y | Set filter / quick filter |
| Ctrl+S / Ctrl+B | Only the selected files / plain view (all files below) |
| Ctrl+Q | Quick view: the other side previews the file |
| Ctrl+E / Ctrl+U / Ctrl+R | Same folder in the other panel / swap / refresh |
| Alt+V / Alt+S | Compare folders / synchronize |
| Alt+M | Multi rename |
| Ctrl+K | Create checksums |
| Enter, Ctrl+PgDn | Open an archive as a folder |
| Ctrl+Space / Ctrl+D | Command line / shell |
| Alt+1 … Alt+0 | Favorite tools |
| Alt+C | Comment |
| Tab, or ←/→ across the centre | Switch panels / move between the three windows |

Sorting by name is natural, as in Finder and FreeCommander: case doesn't
matter, numbers sort by value (`file2` before `file10`), and a name sorts
before its longer variants (`a.txt` before `a-b.txt`).

Help → Keyboard shortcuts lists them all, built from the same table as the
menus.

**Mouse:** click moves the cursor, double-click opens, the middle button
selects, the right button opens the context menu, and the wheel scrolls. Click
a menu title on the status line, or a key on the bottom bar.

If your terminal keeps F1/F10/F11 or Alt for itself, use the menus (Esc) or
click the bottom bar. On macOS, turn on "Use Option as Meta key" (Terminal) or
"Left Option key: Esc+" (iTerm2) for Alt. macOS also keeps Ctrl+F2 … Ctrl+F8
for moving the keyboard focus: sort with Ctrl+O instead, or turn those off in
System Settings → Keyboard → Keyboard Shortcuts → Keyboard.

### Dialogs and long jobs

Dialogs take Tab or ↑/↓ between fields, and Space or ←/→ to change a choice.
Enter confirms and Esc cancels. Copy, move, delete, pack, search, checksums,
split, combine and synchronize run in the background with a progress bar, and
Esc asks whether to cancel.

When a copied file already exists you're asked: **[Y]es, [A]ll, [O]lder all,
[N]o, [S]kip all, [R]ename**. Press the letter or click the choice; Enter keeps
the existing file, as it does whenever something would be replaced. The copy
dialog can set the same for the whole
job, and has an *Only files* filter.

**Undo (Ctrl+Z)** takes back renames, multi renames and moves, the last 20 of
the session. It never overwrites anything: an item whose old name is taken
again is reported and stays where it is. Files a move replaced cannot come back.

**Archives** (zip, tar, tar.gz, tar.bz2) open as folders in the panel. F3 views
a file and F5 copies out, or in from the other panel; Del deletes from the
archive. Commands that need real files are switched off there. File → Test
archive reads an archive to its end to find damage, and Update archive adds the
selected files that are new or newer. tar.bz2 archives can only be read.

**Permissions (Alt+P)** takes what `chmod` takes (`644`, `u+x,go-w`, `a=rX`), or
choose them per owner, group and others. With *Include subfolders*, links are
left alone.

**History:** commands, folders and searches are kept between sessions in
`history.json` next to the settings, readable only by you. Turn it off in
Settings (which deletes the file) or empty it with Tools → Clear history. In the
Search dialog, Ctrl+P and Ctrl+N recall earlier entries.

Name filters (select group, set filter, search, copy) take FreeCommander's
syntax: `*.txt;*.doc` (either), `pdf&inv` (both), `~*.bak` (all but), or
`re:^a.*z$` (regular expression).

**Viewer (F3):** PgUp/PgDn or ←/→ page, ↑/↓ line, Home/End, Space search
(Enter = next), F1 hex/text, F2 print, W wrap, Esc exit. Files that aren't
UTF-8 are shown as DOS code page 437.

## Settings file

`kf.json` lives in your config directory (shown in Settings, F12), or wherever
`KF_CFG` points. Tools → Define favorite tools opens it in your editor.

```json
"favorite_tools": [
  { "label": "Disk usage of folder", "command": "du -sh %d", "pause": true },
  { "label": "Diff with other side",  "command": "diff %f %o/%n | less" }
],
"favorites": [
  { "name": "Projects", "path": "/Users/me/git", "other": "/Users/me/Downloads" }
],
"launchers": [ { "ext": "md", "command": "glow %f" } ],
"compare_command": "diff -u %1 %2 | less",
"size_format": "short",
"use_trash": true,
"enter_action": "open"
```

- **Placeholders** (each one shell-quoted): `%f` file path, `%n` file name, `%d` active folder, `%o` other folder, `%m` the selection.
- **`favorites`**: a favorite with `other` sets both panels.
- **`launchers`**: open files of an extension with a program. Without one, the system's default application is used. On Linux that is the one set with `xdg-mime default APP.desktop TYPE`; `kf` says so if there is none.
- **`size_format`**: `short` (default) shows sizes as Finder does, `20 KB`, `5.5 MB`: in 1000s on macOS and in 1024s elsewhere, like FreeCommander and Windows. `bytes` shows exact sizes, `20,457`. The free space at the bottom of each panel follows the same setting. The bottom border always shows the other form for the file under the cursor. F12 changes it too.
- **`enter_action`**: what Enter does to a file. `open` (default), `view` or `edit`.
- **`archivers`**: external programs for 7z, xz, bz2, lzh, arj and rar, using `%a` archive, `%m` files and `%d` target folder. zip, tar and tar.gz are built in.

## Layout of the code

```
main.go                  flags, config, start the UI
internal/config          settings file (JSON), KF_CFG
internal/fsys            listing, sorting, volumes, copy/move, name patterns,
                         checksums, split/combine, wipe
internal/archive         zip / tar / gzip built in
internal/trash           move to the desktop's trash (macOS, freedesktop, Windows)
internal/comments        Alt+C comment store
internal/ui              tcell screen; commands.go is the command table behind
                         the menus, keys and Help > Keyboard shortcuts
```

## Reference material

The screen was built against a screenshot of Stereo Shell, the original 16-bit
DOS program, and its help file. The commands and keys were built against
FreeCommander XE's help. These belong to their authors and are not included in
this repository.

## License

Copyright 2026 Colin Meeks. Licensed under the
[Apache License, Version 2.0](LICENSE). See [NOTICE](NOTICE).
