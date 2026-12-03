package cloudsync

import (
	"encoding/json"
	"errors"
	"github.com/OUBIGFA/FreeFolio/internal/fsutil"
	"os"
	"path/filepath"
	"time"
)

// Receipt records only versions actually compared with the selected service
// during this run. The common merge baseline alone is not a sync receipt.
type Receipt struct {
	Version            int               `json:"version"`
	Checked            time.Time         `json:"checked"`
	Files              map[string]string `json:"files"`
	Conflicts, Skipped []string
	Error              string `json:"error,omitempty"`
}

func receiptPath(c Config, sp Space, stateDir string) string {
	key := hashBytes([]byte(c.TargetID() + "\x00" + sp.ID + "\x00" + sp.Root + "\x00" + sp.Remote))[:32]
	return filepath.Join(stateDir, "receipts", key+".json")
}
func ReadReceipt(c Config, sp Space, stateDir string) (Receipt, error) {
	var r Receipt
	data, err := os.ReadFile(receiptPath(c, sp, stateDir))
	if err != nil {
		return r, err
	}
	if err = json.Unmarshal(data, &r); err != nil {
		return r, err
	}
	if r.Version != 1 {
		return r, errors.New("unsupported sync receipt")
	}
	return r, nil
}
func writeReceipt(c Config, sp Space, stateDir string, r Receipt) error {
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(receiptPath(c, sp, stateDir), data, 0600)
}

// Excluded reports paths deliberately outside cloud synchronization.
func Excluded(rel string) bool { return excluded(rel) }
