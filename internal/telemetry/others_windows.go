//go:build windows

package telemetry

import (
	"context"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// ReadOthers reads what programs other than the processes own, and those
// they started, do with this computer's graphics card, from Windows'
// per-process counters, which cover every card and need no admin rights.
// It's false where that can't be told, such as on a Windows whose counters
// have names in another language.
func ReadOthers(ctx context.Context, own []int) (Others, bool) {
	parents, names, err := windowsProcesses()
	if err != nil {
		return Others{}, false
	}
	mine := family(parents, own)
	for pid, name := range names {
		if strings.EqualFold(name, serverName+".exe") {
			mine[pid] = true
		}
	}
	out, err := run(ctx, "typeperf", "-sc", "1",
		`\GPU Process Memory(*)\Dedicated Usage`,
		`\GPU Engine(*engtype_3D)\Utilization Percentage`,
		`\GPU Engine(*engtype_VideoEncode)\Utilization Percentage`)
	if err != nil {
		return Others{}, false
	}
	return windowsOthers(parseTypeperf(out), mine)
}

// windowsProcesses are each process's parent and program name.
func windowsProcesses() (parents map[int]int, names map[int]string, err error) {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, nil, err
	}
	defer windows.CloseHandle(snapshot)
	parents, names = map[int]int{}, map[int]string{}
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	for err = windows.Process32First(snapshot, &e); err == nil; err = windows.Process32Next(snapshot, &e) {
		pid := int(e.ProcessID)
		parents[pid], names[pid] = int(e.ParentProcessID), windows.UTF16ToString(e.ExeFile[:])
	}
	return parents, names, nil
}
