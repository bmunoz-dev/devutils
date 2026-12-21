package output

import (
	"fmt"

	units "github.com/docker/go-units"
)

// NA is shown when a metric does not exist (e.g. Windows containers),
// instead of a misleading 0.
const NA = "n/d"

// Bytes formats a byte count in base 1024, e.g. "312MiB".
func Bytes(n uint64) string { return units.BytesSize(float64(n)) }

// Percent formats a percentage with one decimal, e.g. "12.3%".
func Percent(p float64) string { return fmt.Sprintf("%.1f%%", p) }

// Rate formats a throughput in bytes per second, e.g. "1.2MiB/s".
func Rate(bytesPerSec float64) string { return units.BytesSize(bytesPerSec) + "/s" }
