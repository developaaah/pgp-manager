// Package icons embeds the tray icons. Sources live in build/tray/.
package icons

import _ "embed"

//go:embed tray-black-32.png
var TemplatePNG []byte

//go:embed tray-white-32.png
var WhitePNG []byte

//go:embed tray-white.ico
var WhiteICO []byte
