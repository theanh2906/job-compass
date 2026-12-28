package web

import "embed"

//go:embed index.html styles.css app.js kanban.js kits.js sources.js logo.svg favicon.svg
var Assets embed.FS
