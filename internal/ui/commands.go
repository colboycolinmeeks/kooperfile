package ui

import (
	"fmt"
	"strings"

	"github.com/colboycolinmeeks/kooperfile/internal/config"
	"github.com/colboycolinmeeks/kooperfile/internal/fsys"
)

// command is one thing the user can do. Menus, the keyboard and the
// Help > Keyboard shortcuts list are all built from the same table, after
// FreeCommander's own list of commands and default shortcuts.
type command struct {
	id    string
	group string // File, Edit, Folder, Favorites, View, Tools, Help
	label string // menu text, '&' marks the hot letter
	keys  string // shortcut as shown to the user
	run   func()
	check func() bool
	off   func() bool
}

func (a *App) addCmd(group, id, label, keys string, run func()) *command {
	c := &command{id: id, group: group, label: label, keys: keys, run: func() {
		if why := a.blocked(id); why != "" {
			a.flash(why)
			return
		}
		run()
	}}
	a.cmds[id] = c
	a.cmdList = append(a.cmdList, c)
	return c
}

// do runs a command by id.
func (a *App) do(id string) {
	if c, ok := a.cmds[id]; ok && (c.off == nil || !c.off()) {
		c.run()
	}
}

// item makes a menu line for a command.
func (a *App) item(id string) mItem {
	c, ok := a.cmds[id]
	if !ok {
		panic("unknown command " + id)
	}
	return mItem{text: c.label, keys: c.keys, do: c.run, check: c.check,
		off: func() bool { return a.blocked(id) != "" || c.off != nil && c.off() }}
}

func (a *App) items(ids ...string) []mItem {
	var out []mItem
	for _, id := range ids {
		if id == "-" {
			out = append(out, sep())
		} else {
			out = append(out, a.item(id))
		}
	}
	return out
}

// noSel disables a command when there is nothing to work on.
func (a *App) noSel() bool { return len(a.selection()) == 0 }

func (a *App) buildCommands() {
	a.cmds = map[string]*command{}
	a.cmdList = nil
	F, E, D, V, T, H := "File", "Edit", "Folder", "View", "Tools", "Help"

	// File
	a.addCmd(F, "open", "&Open", "Enter", a.openCurrent)
	a.addCmd(F, "openwith", "Open &with...", "", a.openWith).off = a.noSel
	a.addCmd(F, "view", "&View", "F3", a.viewCurrent)
	a.addCmd(F, "edit", "&Edit", "F4", a.editCurrent)
	a.addCmd(F, "newfile", "Create and edit a &file...", "Shift+F4", a.newFile)
	a.addCmd(F, "copydlg", "&Copy with dialog...", "F5", func() { a.copyDialog(false) }).off = a.noSel
	a.addCmd(F, "copy", "Cop&y", "Shift+F5", func() { a.quickTransfer(false) }).off = a.noSel
	a.addCmd(F, "movedlg", "&Move with dialog...", "F6", func() { a.copyDialog(true) }).off = a.noSel
	a.addCmd(F, "move", "Mo&ve", "Shift+F6", func() { a.quickTransfer(true) }).off = a.noSel
	a.addCmd(F, "delete", "&Delete", "Del, F8", func() { a.deleteDialog(opTrash) }).off = a.noSel
	a.addCmd(F, "delperm", "Delete &permanently", "Shift+Del", func() { a.deleteDialog(opPermanent) }).off = a.noSel
	a.addCmd(F, "wipe", "Wi&pe...", "Shift+Ctrl+Del", func() { a.deleteDialog(opWipe) }).off = a.noSel
	a.addCmd(F, "rename", "&Rename", "F2", a.renameCurrent).off = a.noSel
	a.addCmd(F, "multirename", "Multi re&name...", "Alt+M", a.multiRename).off = a.noSel
	a.addCmd(F, "comparefiles", "Compare f&iles...", "Ctrl+Alt+V", a.compareFiles)
	a.addCmd(F, "pack", "P&ack...", "Alt+F5", a.packDialog).off = a.noSel
	a.addCmd(F, "unpack", "&Unpack...", "Alt+F6", a.unpackDialog).off = a.noSel
	a.addCmd(F, "openarchive", "Open arc&hive", "Ctrl+PgDn", a.openArchive)
	a.addCmd(F, "testarchive", "Test archi&ve", "", a.testArchives)
	a.addCmd(F, "update", "Update archi&ve...", "", a.updateArchive).off = a.noSel
	a.addCmd(F, "checksums", "Create chec&ksums...", "Ctrl+K", a.createChecksums).off = a.noSel
	a.addCmd(F, "verify", "Verify checksums", "", a.verifyChecksums)
	a.addCmd(F, "split", "Sp&lit...", "", a.splitFile)
	a.addCmd(F, "combine", "Com&bine files...", "", a.combineFiles)
	a.addCmd(F, "properties", "Propert&ies...", "Alt+Enter", a.properties).off = a.noSel
	a.addCmd(F, "attributes", "A&ttributes/Timestamp...", "Shift+Enter, Alt+A", a.attributes).off = a.noSel
	a.addCmd(F, "permissions", "Permissions...", "Alt+P", a.permissions).off = func() bool { return !fsys.HasPerms || a.noSel() }
	a.addCmd(F, "search", "&Search...", "Ctrl+F, Alt+F7", a.search)
	a.addCmd(F, "print", "Pri&nt", "", a.printSelected).off = a.noSel
	a.addCmd(F, "comment", "C&omment...", "Alt+C", a.comment).off = a.noSel
	a.addCmd(F, "exit", "E&xit", "Alt+F4, Alt+X", a.exit)

	// Edit
	a.addCmd(E, "undo", "Un&do rename or move", "Ctrl+Z", a.undoLast)
	a.addCmd(E, "cut", "Cu&t", "Ctrl+X", func() { a.clipFiles(true) }).off = a.noSel
	a.addCmd(E, "copyclip", "&Copy", "Ctrl+C", func() { a.clipFiles(false) }).off = a.noSel
	a.addCmd(E, "paste", "&Paste", "Ctrl+V", a.pasteFiles).off = func() bool { return len(a.clip.paths) == 0 }
	a.addCmd(E, "selectall", "Select &all", "Ctrl+A", func() { a.selectAll(true) })
	a.addCmd(E, "selectfiles", "Select all &files", "", func() { a.selectAll(false) })
	a.addCmd(E, "selgroup", "Select &group...", "+", func() { a.selectGroup(true) })
	a.addCmd(E, "selext", "Select files with same &extension", "Alt++", func() { a.selectSameExt(true) })
	a.addCmd(E, "filterext", "Filter files with same e&xtension", "", a.filterSameExt)
	a.addCmd(E, "selname", "Select files with same na&me", "", func() { a.selectSameName(true) })
	a.addCmd(E, "invert", "&Invert selection", "*", func() { a.invertSelection(true) })
	a.addCmd(E, "invertfiles", "Invert selection - only fi&les", "", func() { a.invertSelection(false) })
	a.addCmd(E, "unselall", "&Unselect all", "", a.unselectAll)
	a.addCmd(E, "unselgroup", "Unselect gr&oup...", "-", func() { a.selectGroup(false) })
	a.addCmd(E, "unselext", "Unselect files with same exte&nsion", "Alt+-", func() { a.selectSameExt(false) })
	a.addCmd(E, "unselname", "Unselect files with same nam&e", "", func() { a.selectSameName(false) })
	a.addCmd(E, "selother", "Select same in other pa&nel", "", a.selectSameInOther)
	a.addCmd(E, "selboth", "Select same files in &both panels", "", a.selectSameBoth)
	a.addCmd(E, "savesel", "&Save selection", "", a.saveSelection)
	a.addCmd(E, "restoresel", "&Restore selection", "", a.restoreSelection)
	a.addCmd(E, "selsave", "Save selection to file...", "", a.saveSelectionFile)
	a.addCmd(E, "selload", "Load selection from file...", "", a.loadSelectionFile)
	a.addCmd(E, "clippath", "Copy full path + name as text", "Alt+Ins", func() { a.copyText(clipPaths) }).off = a.noSel
	a.addCmd(E, "clipname", "Copy name as text", "Shift+Alt+Ins", func() { a.copyText(clipNames) }).off = a.noSel
	a.addCmd(E, "clipdir", "Copy path as text", "Ctrl+Alt+Ins", func() { a.copyText(clipDir) })

	// Folder
	a.addCmd(D, "leftdrive", "Change &left drive...", "Alt+F1", func() { a.driveMenu(0) })
	a.addCmd(D, "rightdrive", "Change &right drive...", "Alt+F2", func() { a.driveMenu(1) })
	a.addCmd(D, "newfolder", "&New...", "F7", a.newFolder)
	a.addCmd(D, "goto", "&Go to folder...", "Alt+G", a.gotoFolder)
	a.addCmd(D, "openother", "Open folder in &other panel", "", a.openInOther)
	a.addCmd(D, "setfilter", "&Set filter...", "Alt+Y", a.setFilter)
	a.addCmd(D, "quickfilter", "&Quick filter...", "Ctrl+Y", a.quickFilter)
	a.addCmd(D, "filteroff", "&Filter off", "", a.filterOff).off = func() bool { return !a.cur().filtered() }
	a.addCmd(D, "dirsizes", "Si&ze of folders", "Alt+F9", a.folderSizes)
	a.addCmd(D, "dirsize", "Size of &selected folders", "Ctrl+F9", a.selectedFolderSizes)
	a.addCmd(D, "history", "&History...", "Alt+Down", a.historyMenu)
	a.addCmd(D, "back", "&Back", "Alt+Left", func() { a.histMove(-1) })
	a.addCmd(D, "forward", "For&ward", "Alt+Right", func() { a.histMove(1) })
	a.addCmd(D, "up", "&Up one level", "Backspace", a.goUp)
	a.addCmd(D, "root", "Root fol&der", "Ctrl+Home", a.goRoot)
	a.addCmd(D, "tree", "&Tree...", "Alt+T, Shift+F7", a.tree)
	a.addCmd(D, "filelist", "&Make folder/file list...", "", a.makeFileList)
	a.addCmd(D, "compare", "&Compare", "Alt+V", a.compareFolders)
	a.addCmd(D, "sync", "S&ynchronize...", "Alt+S", a.synchronize)

	// Favorites
	a.addCmd("Favorites", "favpopup", "&Favorites...", "Alt+Up, Alt+F", a.favoritesPopup)
	a.addCmd("Favorites", "favadd", "Favorites - &add active panel folder", "", func() { a.addFavorite(false) })
	a.addCmd("Favorites", "favadd2", "Favorites - add active and &inactive panel folder", "", func() { a.addFavorite(true) })
	a.addCmd("Favorites", "favaddsel", "Favorites - add &selected", "", a.addFavoriteSelected).off = a.noSel
	a.addCmd("Favorites", "favedit", "Favorites - &edit...", "", a.editFavorites)

	// View
	a.addCmd(V, "toggleview", "&Toggle view (dates/times/comments)", "F9", a.cycleView)
	for i, n := range []string{"&Dates", "T&imes", "&Comments"} {
		i := i
		c := a.addCmd(V, fmt.Sprintf("view%d", i), n, "", func() { a.view = i })
		c.check = func() bool { return a.view == i }
	}
	a.addCmd(V, "quickview", "&Quick view panel", "Ctrl+Q", a.toggleQuickView).check = func() bool { return a.quickView }
	sorts := []struct {
		id, label, keys string
		m               fsys.SortMode
	}{
		{"sortname", "&Name", "Ctrl+F3", fsys.SortName},
		{"sortext", "&Extension", "Ctrl+F4", fsys.SortExt},
		{"sortdate", "&Date/time", "Ctrl+F5", fsys.SortDate},
		{"sortsize", "&Size", "Ctrl+F6", fsys.SortSize},
		{"sortnone", "&Unsorted", "", fsys.SortNone},
	}
	for _, s := range sorts {
		s := s
		a.addCmd(V, s.id, s.label, s.keys, func() { a.sortBy(s.m) }).check = func() bool { return a.cur().Sort == s.m }
	}
	a.addCmd(V, "sortmenu", "Sort by... (menu)", "Ctrl+O", func() { a.popupAt(-1, -1, a.sortItems()) })
	a.addCmd(V, "sortrev", "&Reverse order", "", func() { p := a.cur(); p.Reverse = !p.Reverse; p.resort() }).check = func() bool { return a.cur().Reverse }
	a.addCmd(V, "hidden", "Show &hidden items", "", a.toggleHidden).check = func() bool { return a.cfg.ShowHidden }
	a.addCmd(V, "plain", "&Plain view - files", "Ctrl+B", a.togglePlain).check = func() bool { return a.cur().Plain }
	a.addCmd(V, "dual", "D&ual/one panel", "F10", a.toggleDual).check = func() bool { return !a.single }
	a.addCmd(V, "full", "&Full screen", "F11", a.toggleDisplay).check = func() bool { return a.cfg.Display == config.DisplayFull }
	for _, s := range []string{config.SchemeClassic, config.SchemeANSI, config.SchemeMono} {
		s := s
		a.addCmd(V, "scheme-"+s, map[string]string{
			config.SchemeClassic: "&Classic (VGA colours)",
			config.SchemeANSI:    "&Terminal palette",
			config.SchemeMono:    "&Black and white",
		}[s], "", func() { a.setScheme(s) }).check = func() bool { return a.cfg.Scheme == s }
	}
	a.addCmd(V, "refresh", "&Refresh", "Ctrl+R", a.refresh)
	a.addCmd(V, "swap", "S&wap", "Ctrl+U", a.swapPanels)
	a.addCmd(V, "same", "Same f&older", "Ctrl+E", a.sameFolder)
	a.addCmd(V, "onlysel", "Only &selected files", "Ctrl+S", a.toggleOnlySelected).check = func() bool { return a.cur().OnlySel }
	a.addCmd(V, "resetview", "Reset vie&w", "", a.resetView)
	a.addCmd(V, "viewpopup", "Popup menu for views", "Shift+F1", a.viewPopup)
	a.addCmd(V, "context", "Context menu", "Shift+F10", a.contextMenu)

	// Tools
	a.addCmd(T, "settings", "&Settings...", "F12", a.setup)
	a.addCmd(T, "savesettings", "Sa&ve settings", "", a.saveSetup)
	a.addCmd(T, "backup", "&Backup all settings...", "", a.backupSettings)
	a.addCmd(T, "restore", "R&estore all settings...", "", a.restoreSettings)
	a.addCmd(T, "clearhistory", "&Clear history...", "", a.clearHistory)
	a.addCmd(T, "definetools", "&Define favorite tools...", "", a.editConfig)
	a.addCmd(T, "run", "&Run... (command line)", "Ctrl+Space", a.commandLine)
	a.addCmd(T, "shell", "S&hell", "Ctrl+D", a.shell)

	// Help
	a.addCmd(H, "help", "&Contents", "F1", a.showHelp)
	a.addCmd(H, "keys", "&Keyboard shortcuts", "", a.showKeys)
	a.addCmd(H, "whatsnew", "&What's new in "+Version, "", a.whatsNew)
	a.addCmd(H, "about", "&About...", "", a.about)

	a.addCmd("", "menu", "Menu bar", "Esc", func() { a.menuBar(0) })

	a.buildMenus()
}

// buildMenus defines the menu bar, following FreeCommander's main menu.
func (a *App) buildMenus() {
	a.bar = []barMenu{
		{"&File", func() []mItem {
			return a.items("open", "openwith", "view", "edit", "newfile", "-",
				"copydlg", "copy", "movedlg", "move", "delete", "delperm", "wipe", "-",
				"rename", "multirename", "comparefiles", "-",
				"pack", "unpack", "openarchive", "testarchive", "update", "-",
				"checksums", "verify", "split", "combine", "-",
				"properties", "attributes", "permissions", "comment", "search", "print", "-", "exit")
		}},
		{"&Edit", func() []mItem {
			return append(a.items("undo", "-", "cut", "copyclip", "paste", "-",
				"selectall", "selectfiles", "selgroup", "selext", "filterext", "selname", "invert", "invertfiles", "-",
				"unselall", "unselgroup", "unselext", "unselname", "-",
				"selother", "selboth", "savesel", "restoresel", "selsave", "selload", "-"),
				mItem{text: "Copy to &clipboard", sub: func() []mItem { return a.items("clippath", "clipname", "clipdir") }})
		}},
		{"F&older", func() []mItem {
			return append(a.items("leftdrive", "rightdrive", "-", "newfolder", "goto", "openother", "-"),
				append([]mItem{{text: "&Filter", sub: func() []mItem { return a.items("setfilter", "quickfilter", "filterext", "filteroff") }}},
					a.items("dirsizes", "dirsize", "-", "history", "back", "forward", "up", "root", "tree", "-",
						"filelist", "compare", "sync")...)...)
		}},
		{"F&avorites", a.favoritesMenu},
		{"&View", func() []mItem {
			return append(a.items("toggleview", "view0", "view1", "view2", "-", "quickview", "tree"),
				append([]mItem{
					{text: "S&ort by", keys: a.cmds["sortmenu"].keys, sub: a.sortItems},
					{text: "S&how", sub: func() []mItem { return a.items("hidden") }},
				}, append(a.items("plain", "-", "dual", "full"),
					append([]mItem{{text: "Color sc&hemes", sub: func() []mItem {
						return a.items("scheme-classic", "scheme-ansi", "scheme-mono")
					}}}, a.items("-", "refresh", "swap", "same", "onlysel", "resetview")...)...)...)...)
		}},
		{"&Tools", func() []mItem {
			return append(a.items("settings", "savesettings", "backup", "restore", "clearhistory", "-"),
				append([]mItem{{text: "&Favorite tools", sub: a.toolsMenu}},
					a.items("definetools", "-", "run", "shell")...)...)
		}},
		{"&Help", func() []mItem { return a.items("help", "keys", "-", "whatsnew", "about") }},
	}
}

// sortItems are the sort orders: View > Sort by, and Ctrl+O.
func (a *App) sortItems() []mItem {
	return a.items("sortname", "sortext", "sortdate", "sortsize", "sortnone", "-", "sortrev")
}

// favoritesMenu is the Favorites pull-down: the favorites themselves,
// then FreeCommander's add/edit commands.
func (a *App) favoritesMenu() []mItem {
	var items []mItem
	for i, f := range a.cfg.Favorites {
		f := f
		text := f.Name
		if i < 10 {
			text = fmt.Sprintf("&%d %s", (i+1)%10, f.Name)
		}
		items = append(items, mItem{text: text, keys: clipLeft(f.Path, 30), do: func() { a.openFavorite(f) }})
	}
	if len(items) > 0 {
		items = append(items, sep())
	}
	return append(items, a.items("favadd", "favadd2", "favaddsel", "favedit")...)
}

// toolsMenu lists the favorite tools (user defined programs).
func (a *App) toolsMenu() []mItem {
	var items []mItem
	for i, u := range a.cfg.UserFuncs {
		if i >= config.MaxUserFuncs {
			break
		}
		u := u
		label := u.Label
		if label == "" {
			label = u.Command
		}
		items = append(items, mItem{text: label, keys: fmt.Sprintf("Alt+%d", (i+1)%10), do: func() { a.runTool(u) }})
	}
	if len(items) == 0 {
		items = append(items, mItem{text: "(none defined)", off: func() bool { return true }})
	}
	return items
}

// contextMenu is Shift+F10 or the right mouse button: the commands that
// apply to the item under the cursor or the selection.
func (a *App) contextMenu() {
	a.contextMenuAt(-1, -1)
}

func (a *App) contextMenuAt(x, y int) {
	sel := a.selection()
	if len(sel) == 0 {
		a.popupAt(x, y, a.items("newfolder", "newfile", "paste", "-", "selectall", "selgroup", "-", "refresh", "properties"))
		return
	}
	items := a.items("open", "openwith", "view", "edit", "-")
	if len(sel) == 1 && a.isArchive(sel[0]) {
		items = append(items, a.items("openarchive", "unpack", "testarchive", "-")...)
	}
	if len(sel) == 1 {
		if _, ok := fsys.HashMethodFor(sel[0]); ok {
			items = append(items, a.items("verify", "-")...)
		}
	}
	items = append(items, a.items("cut", "copyclip", "-", "copydlg", "movedlg", "rename", "delete", "-", "pack", "checksums")...)
	items = append(items, mItem{text: "Favorite &tools", sub: a.toolsMenu}, mItem{text: "Copy to c&lipboard", sub: func() []mItem { return a.items("clippath", "clipname", "clipdir") }})
	items = append(items, a.items("-", "comment", "attributes", "permissions", "properties")...)
	a.popupAt(x, y, items)
}

// popupAt opens a menu at the mouse position, or next to the cursor line
// when x is negative.
func (a *App) popupAt(x, y int, items []mItem) {
	if x < 0 {
		x0, _ := a.sideFrame(a.hook)
		x = x0 + 4
		y = 4
		p := a.cur()
		if a.foc == focusDirs {
			cx, _ := a.centreInner()
			x, y = cx+2, 3+p.dcur-p.dtop+1
		} else {
			y = 3 + p.fcur - p.ftop + 1
		}
	}
	a.popup(x, y, items, false)
}

// viewPopup is Shift+F1: the view settings as one menu.
func (a *App) viewPopup() {
	a.popupAt(-1, -1, a.items("view0", "view1", "view2", "-", "sortname", "sortext", "sortdate", "sortsize", "sortnone", "sortrev", "-",
		"quickview", "plain", "hidden", "onlysel", "dual", "full"))
}

// keyList is Help > Keyboard shortcuts.
func (a *App) showKeys() {
	var items []string
	group := ""
	for _, c := range a.cmdList {
		if c.keys == "" || c.group == "" {
			continue
		}
		if c.group != group {
			if group != "" {
				items = append(items, "")
			}
			group = c.group
			items = append(items, strings.ToUpper(group))
		}
		_, label := hot(c.label)
		items = append(items, fmt.Sprintf("  %-40s %s", strings.TrimSuffix(label, "..."), c.keys))
	}
	items = append(items, "", "SELECTING (Norton Commander mode)",
		"  Mark item and move down                  Space, Ins",
		"  Mark while moving                        Shift+Up, Shift+Down",
		"  Quick search                             type the first letters",
		"", "COMMAND LINE (Ctrl+Space)",
		"  Insert name of the selected item         Ctrl+Enter, Ctrl+J",
		"  Insert path + name of the selected item  Ctrl+O",
		"  Insert current folder                    Ctrl+Space",
		"  Previous / next command                  Up, Down",
		"", "MOUSE",
		"  Click: move cursor. Double click: open. Middle button: mark.",
		"  Right button: context menu. Click a menu title or an F-key.")
	a.runList(&listBox{title: "Keyboard shortcuts", items: items, full: true, footer: "Esc = close"})
}
