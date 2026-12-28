// Package images embeds the two GoRoCE animations shared with the console.
package images

import "embed"

//go:embed goroce.svg goroce-mark.svg
var Brand embed.FS
