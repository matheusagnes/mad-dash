package tools

import "slices"

// All has every tool, in the order a person reads them when choosing what a token may do.
var All = slices.Concat(orientation, clients, connections, connectedAccounts, semantic, meaning, drawings, dashboardTools, places, happenings, sharing, notices, asFiles)

var confirm = Argument{Name: "confirm", Type: boolean, Description: "Must be true.", Required: true}
