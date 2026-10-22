package catalog

import "slices"

// Icons is the closed set of point icons a layer may declare. The frontend
// ships one drawing per name (apps/frontend/src/map/icons/drawings.ts):
// adding an icon takes a drawing there and its name here, never a change of
// the rendering.
var Icons = []string{
	"gare",
	"aeroport",
	"port",
	"usine",
	"centrale",
	"nucleaire",
	"hydraulique",
	"eolien",
	"solaire",
	"thermique",
	"bioenergies",
	"stockage",
	"terminal-methanier",
	"autre",
}

// KnownIcon reports whether name is in the icon set.
func KnownIcon(name string) bool {
	return slices.Contains(Icons, name)
}
