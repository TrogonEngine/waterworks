package roomgi

import (
	_ "embed"

	"github.com/trogonengine/trogon/core/contracts/gfx/ibl"
)

//go:generate go run github.com/trogonengine/trogon/cmd/assetbake sky -size 64 -out sky_day.ibl testdata/sky_day.hdr
//go:generate go run github.com/trogonengine/trogon/cmd/assetbake sky -size 16 -out sky_day_small.ibl testdata/sky_day.hdr

//go:embed sky_day.ibl
var dayData []byte

//go:embed sky_day_small.ibl
var smallDayData []byte

var day, smallDay = mustDaylight(dayData), mustDaylight(smallDayData)

func mustDaylight(data []byte) *ibl.Map {
	sky, err := ibl.Decode(data)
	if err != nil {
		panic(err)
	}
	return sky
}

// Daylight supplies the entry hall's sky for the normal and software
// review configurations. Custom probe sizes retain the procedural sky.
func Daylight(size uint32) *ibl.Map {
	switch size {
	case day.Size:
		return day
	case smallDay.Size:
		return smallDay
	}
	return nil
}
