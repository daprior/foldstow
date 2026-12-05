package webui

import "mime"

func init() {
	// Go's table does not know the web app manifest; browsers want the proper type.
	_ = mime.AddExtensionType(".webmanifest", "application/manifest+json")
}
