package camp

import "time"

func mustExpire() time.Time { return time.Now().Add(time.Hour) }
