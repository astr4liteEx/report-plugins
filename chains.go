package reportplugins

import _ "embed"

// Chains is chains/report-plugins.yaml, the report-tui chains that
// `report plugins-setup chains` installs.
//
//go:embed chains/report-plugins.yaml
var Chains []byte
