//go:build windows

package procmem

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	processQueryInfo = 0x0400
	processReadMem   = 0x0010
	memCommit        = 0x1000
	readableMask     = 0xEE
)

type memoryBasicInformation struct {
	BaseAddress       uintptr
	AllocationBase    uintptr
	AllocationProtect uint32
	RegionSize        uintptr
	State             uint32
	Protect           uint32
	Type              uint32
}

func scanMemoryOS(pid int, pattern string, contextSize int, mode string, llmMode bool) ([]ScanResult, error) {
	hProc, err := windows.OpenProcess(processQueryInfo|processReadMem, false, uint32(pid))
	if err != nil {
		return []ScanResult{{Summary: fmt.Sprintf("Error: Cannot open process %d (%v)", pid, err)}}, nil
	}
	defer windows.CloseHandle(hProc)

	useHex := mode == "hex" || (mode == "auto" && isHexPattern(pattern))
	var needle, mask []byte
	if useHex {
		var err error
		needle, mask, err = parseHexPattern(pattern)
		if err != nil {
			return nil, err
		}
	}

	var results []ScanResult
	currAddr := uintptr(0)
	maxAddr := uintptr(0x7FFFFFFFFFFF)

	kernel32 := windows.NewLazyDLL("kernel32.dll")
	virtualQueryEx := kernel32.NewProc("VirtualQueryEx")
	readProcessMemory := kernel32.NewProc("ReadProcessMemory")

	for currAddr < maxAddr {
		var mbi memoryBasicInformation
		ret, _, _ := virtualQueryEx.Call(
			uintptr(hProc),
			currAddr,
			uintptr(unsafe.Pointer(&mbi)),
			unsafe.Sizeof(mbi),
		)
		if ret == 0 {
			break
		}

		if mbi.State == memCommit && (mbi.Protect&readableMask) != 0 {
			buf := make([]byte, mbi.RegionSize)
			var read uintptr
			ok, _, _ := readProcessMemory.Call(
				uintptr(hProc),
				uintptr(mbi.BaseAddress),
				uintptr(unsafe.Pointer(&buf[0])),
				uintptr(mbi.RegionSize),
				uintptr(unsafe.Pointer(&read)),
			)
			if ok != 0 && read > 0 {
				data := buf[:read]
				var offsets []int
				if useHex {
					offsets = findPattern(data, needle, mask)
				} else {
					offsets = findString(data, pattern)
				}
				for _, off := range offsets {
					if llmMode {
						ctx := formatContext(data, off, mbi.BaseAddress, contextSize)
						results = append(results, ScanResult{Context: &ctx})
					} else {
						start := off - contextSize
						if start < 0 {
							start = 0
						}
						end := off + contextSize
						if end > len(data) {
							end = len(data)
						}
						addr := uint64(mbi.BaseAddress) + uint64(off)
						results = append(results, ScanResult{
							Summary: fmt.Sprintf("Addr: 0x%x\nHex: %x", addr, data[start:end]),
						})
					}
				}
			}
		}

		next := mbi.BaseAddress + mbi.RegionSize
		if next <= currAddr {
			break
		}
		currAddr = next
	}
	return results, nil
}
