package metrics

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestProcessesAndHistory(t *testing.T) {
	root := t.TempDir()
	for i := 1; i <= 14; i++ {
		dir := filepath.Join(root, fmt.Sprint(i))
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "status"), []byte(fmt.Sprintf("Name:\tjob\nPid:\t%d\nVmRSS:\t%d kB\n", i, i*100)), 0600); err != nil {
			t.Fatal(err)
		}
	}
	list, err := Processes(root)
	if err != nil || len(list) != 10 || list[0].RSS != 1400*1024 || list[9].PID != 5 {
		t.Fatalf("process list: %v, %v", list, err)
	}
	c := NewCollector()
	for i := 0; i < 66; i++ {
		c.sample()
	}
	m := c.Current()
	if len(m.History) != 61 || m.PanelRSS == 0 || m.MemTotalBytes == 0 || m.DiskTotal == 0 {
		t.Fatal("metric history or live readings missing")
	}
}
