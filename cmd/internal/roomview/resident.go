package roomview

// Parts is a set of the parts of the level that the view streams.
type Parts uint8

const (
	PartPumps Parts = 1 << iota
	PartYard
	PartDepot
	PartSluice
	PartStock
	PartMaps
)

// Resident returns the streamed parts that are loaded now. A soak counts
// the load and unload cycles from its changes.
func (c *View) Resident() Parts {
	var p Parts
	for _, v := range []struct {
		part Parts
		on   bool
	}{
		{PartPumps, c.hub.active},
		{PartYard, c.yardParts.active},
		{PartDepot, c.depotParts.active},
		{PartSluice, len(c.sluice) > 0},
		{PartStock, c.stock.count > 0},
		{PartMaps, c.maps.art.ready},
	} {
		if v.on {
			p |= v.part
		}
	}
	return p
}
