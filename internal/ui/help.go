package ui

import _ "embed"

// helpText is shown by Alt-H. Like STS.HLP it is plain text; put a kf.hlp
// in the config directory to replace it.
//
//go:embed help.txt
var helpText []byte
