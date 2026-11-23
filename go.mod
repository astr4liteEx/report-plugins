module github.com/astr4liteEx/rpt-plugins

go 1.27.0

toolchain go1.27.4

require (
	github.com/astr4liteEx/checks v0.0.0
	github.com/astr4liteEx/rpt v0.2.0
	github.com/astr4liteEx/rpt/sdk v0.2.0
	github.com/santhosh-tekuri/jsonschema/v6 v6.0.3
	go.yaml.in/yaml/v3 v3.0.6
	golang.org/x/text v0.44.0
)

replace github.com/astr4liteEx/checks => ../checks
