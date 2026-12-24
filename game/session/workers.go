package session

import (
	"os"
	"strconv"
)

// systemWorkers is how many systems a session runs at the same time, as
// core.App.SetSystemWorkers takes it: the integer in TROGON_SYSTEM_WORKERS
// (trogon.SystemWorkersEnv, which game code may not import), else 0 for
// core.DefaultWorkers. Set it to 1 to run the systems one after another,
// to debug; the results are the same either way.
func systemWorkers() int {
	n, err := strconv.Atoi(os.Getenv("TROGON_SYSTEM_WORKERS"))
	if err != nil {
		return 0
	}
	return n
}
