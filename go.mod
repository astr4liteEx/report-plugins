module github.com/astr4liteEx/report-plugins

go 1.27.0

toolchain go1.27.5

require (
	github.com/astr4liteEx/report v0.3.0
	github.com/astr4liteEx/report/sdk v0.3.0
	github.com/astr4liteEx/prosecheck v0.1.0
	github.com/charmbracelet/x/term v0.2.2
	github.com/santhosh-tekuri/jsonschema/v6 v6.0.3
	go.yaml.in/yaml/v3 v3.0.6
	golang.org/x/text v0.44.0
)

require (
	charm.land/lipgloss/v2 v2.0.1 // indirect
	github.com/astr4liteEx/chainkit v0.1.1
	github.com/charmbracelet/colorprofile v0.4.2 // indirect
	github.com/charmbracelet/ultraviolet v0.0.0-20260205113103-524a6607adb8 // indirect
	github.com/charmbracelet/x/ansi v0.11.6 // indirect
	github.com/charmbracelet/x/termios v0.1.1 // indirect
	github.com/charmbracelet/x/windows v0.2.2 // indirect
	github.com/clipperhouse/displaywidth v0.11.0 // indirect
	github.com/clipperhouse/uax29/v2 v2.7.0 // indirect
	github.com/lucasb-eyer/go-colorful v1.3.0 // indirect
	github.com/mattn/go-runewidth v0.0.20 // indirect
	github.com/muesli/cancelreader v0.2.2 // indirect
	github.com/rivo/uniseg v0.4.7 // indirect
	github.com/xo/terminfo v0.0.0-20220910002029-abceb7e1c41e // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/sys v0.47.0 // indirect
)

replace github.com/astr4liteEx/chainkit => ../chainkit

replace github.com/astr4liteEx/report => ../report

replace github.com/astr4liteEx/report/sdk => ../report/sdk

replace github.com/astr4liteEx/prosecheck => ../prosecheck
