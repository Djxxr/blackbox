package web

import (
	"time"

	"blackbox/internal/frames"
)

func mangoLogs() []*frames.Session { return frames.Logs(time.Now().Add(-logsBack)) }
