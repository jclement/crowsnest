//go:build !guest

package main

import "embed"

//go:embed all:bundle
var assets embed.FS
