package rptplugins

import _ "embed"

// Chains is chains/rpt-plugins.yaml, the rpt-tui chains that
// `rpt plugins-setup chains` installs.
//
//go:embed chains/rpt-plugins.yaml
var Chains []byte
