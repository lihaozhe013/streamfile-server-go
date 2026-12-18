package logging

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// AppendDebugLog writes a timestamped line to debug.log under dataRoot. Logging
// is best-effort and never prevents the server from starting or responding.
func AppendDebugLog(dataRoot, message string) {
	line := fmt.Sprintf("%s %s\n", time.Now().UTC().Format("2006-01-02T15:04:05.000Z"), message)
	file, err := os.OpenFile(filepath.Join(dataRoot, "debug.log"), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o666)
	if err != nil {
		return
	}
	_, _ = file.WriteString(line)
	_ = file.Close()
}
