package metrics

import (
	"bufio"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

type Process struct {
	Name string `json:"name"`
	PID  int    `json:"pid"`
	RSS  uint64 `json:"rss"`
}

func readProcess(path string) (Process, error) {
	var p Process
	f, err := os.Open(path)
	if err != nil {
		return p, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		key, value, _ := strings.Cut(sc.Text(), ":")
		switch key {
		case "Name":
			p.Name = strings.TrimSpace(value)
		case "Pid":
			p.PID, _ = strconv.Atoi(strings.TrimSpace(value))
		case "VmRSS":
			kb, _, _ := strings.Cut(strings.TrimSpace(value), " ")
			size, _ := strconv.ParseUint(kb, 10, 64)
			p.RSS = size * 1024
			return p, nil
		}
	}
	return p, sc.Err()
}

// Read only the kernel's status fields. Command lines and environments can contain credentials.
func Processes(root string) ([]Process, error) {
	dir, err := os.Open(root)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	list := make([]Process, 0, 11)
	for {
		names, err := dir.Readdirnames(64)
		if err != nil && len(names) == 0 {
			if err == io.EOF {
				break
			}
			return nil, err
		}
		for _, name := range names {
			if _, err := strconv.Atoi(name); err != nil {
				continue
			}
			p, err := readProcess(filepath.Join(root, name, "status"))
			if err != nil || p.PID <= 0 || p.RSS == 0 {
				continue
			}
			if len(list) == 10 && list[9].RSS >= p.RSS {
				continue
			}
			list = append(list, p)
			sort.Slice(list, func(i, j int) bool { return list[i].RSS > list[j].RSS })
			if len(list) > 10 {
				list = list[:10]
			}
		}
	}
	return list, nil
}
