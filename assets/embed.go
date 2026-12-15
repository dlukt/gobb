package assets

import "embed"

// Files are the source assets embedded into the production binary.
// Tailwind compilation is a build-time step; Go serves these bytes as-is.
//
//go:embed css/app.css css/tokens.css css/ui.css js/datastar.js js/shadcn-templ-*.js js/extensions/*.js
var Files embed.FS
