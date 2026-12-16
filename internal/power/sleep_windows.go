//go:build windows

package power

import (
	"syscall"
	"unsafe"
)

// SleepStatus is the AC/DC standby timeout and lid close action snapshot
// (away-spec.md section 7.2, TASK-381): 0 standby seconds means never;
// lid action 1 = sleep, 2 = hibernate, 0 = do nothing, 3 = shut down.
type SleepStatus struct {
	ACStandbySeconds int
	DCStandbySeconds int
	ACLidAction      int
	DCLidAction      int
	Known            bool
}

// SleepEnabled reports whether Windows is configured to sleep on AC or DC
// through a standby timeout or a sleep/hibernate lid action.
func (s SleepStatus) SleepEnabled() bool {
	if !s.Known {
		return false
	}
	return s.ACEnabled() || s.DCEnabled()
}

// ACEnabled reports whether sleep is enabled while on AC power.
func (s SleepStatus) ACEnabled() bool {
	return s.ACStandbySeconds > 0 || s.ACLidAction == 1 || s.ACLidAction == 2
}

// DCEnabled reports whether sleep is enabled while on battery.
func (s SleepStatus) DCEnabled() bool {
	return s.DCStandbySeconds > 0 || s.DCLidAction == 1 || s.DCLidAction == 2
}

const (
	regHKeyLocalMachine = uintptr(0x80000002)
	regKeyRead          = 0x20019
	regDword            = 4
	regSz               = 1
)

var (
	advapi32           = syscall.NewLazyDLL("advapi32.dll")
	procRegOpenKeyExW  = advapi32.NewProc("RegOpenKeyExW")
	procRegQueryValueW = advapi32.NewProc("RegQueryValueExW")
	procRegCloseKey    = advapi32.NewProc("RegCloseKey")
)

func regOpenRead(path string) (uintptr, bool) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return 0, false
	}
	var h uintptr
	r, _, _ := procRegOpenKeyExW.Call(regHKeyLocalMachine, uintptr(unsafe.Pointer(p)), 0, regKeyRead, uintptr(unsafe.Pointer(&h)))
	return h, r == 0
}

func regReadString(path, name string) (string, bool) {
	h, ok := regOpenRead(path)
	if !ok {
		return "", false
	}
	defer procRegCloseKey.Call(h)
	n, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return "", false
	}
	var typ uint32
	var size uint32
	r, _, _ := procRegQueryValueW.Call(h, uintptr(unsafe.Pointer(n)), 0, uintptr(unsafe.Pointer(&typ)), 0, uintptr(unsafe.Pointer(&size)))
	if r != 0 || typ != regSz || size == 0 {
		return "", false
	}
	buf := make([]uint16, size/2+1)
	r, _, _ = procRegQueryValueW.Call(h, uintptr(unsafe.Pointer(n)), 0, uintptr(unsafe.Pointer(&typ)), uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
	if r != 0 {
		return "", false
	}
	return syscall.UTF16ToString(buf), true
}

func regReadDWORD(path, name string) (int, bool) {
	h, ok := regOpenRead(path)
	if !ok {
		return 0, false
	}
	defer procRegCloseKey.Call(h)
	n, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return 0, false
	}
	var typ uint32
	var value uint32
	size := uint32(4)
	r, _, _ := procRegQueryValueW.Call(h, uintptr(unsafe.Pointer(n)), 0, uintptr(unsafe.Pointer(&typ)), uintptr(unsafe.Pointer(&value)), uintptr(unsafe.Pointer(&size)))
	if r != 0 || typ != regDword || size < 4 {
		return 0, false
	}
	return int(value), true
}

// Sleep queries the active power scheme's AC/DC standby timeout and lid
// close action from the registry (never localized powercfg text, D24).
func Sleep() (SleepStatus, error) {
	const powerSchemes = `SYSTEM\CurrentControlSet\Control\Power`
	scheme, ok := regReadString(powerSchemes+`\User\PowerSchemes`, "ActivePowerScheme")
	if !ok || scheme == "" {
		return SleepStatus{}, ErrUnavailable
	}
	const (
		sleepSub   = "238c9fa8-0aad-41ed-83f4-97be242c8f20"
		standbySet = "29f6c1db-86da-48c5-9fdb-f2b67b1f44da"
		buttonsSub = "4f971e89-eebd-4455-a8de-9e59040e7347"
		lidSet     = "5ca83367-6e45-459f-a27b-476b1d01c936"
	)
	read := func(sub, set string) (ac, dc int, ok bool) {
		base := powerSchemes + `\User\PowerSchemes\` + scheme + `\` + sub + `\` + set
		ac, acOK := regReadDWORD(base, "ACSettingIndex")
		dc, dcOK := regReadDWORD(base, "DCSettingIndex")
		if !acOK && !dcOK {
			fallback := powerSchemes + `\PowerSettings\` + sub + `\` + set + `\DefaultPowerSchemeValues\` + scheme
			ac, acOK = regReadDWORD(fallback, "ACSettingIndex")
			dc, dcOK = regReadDWORD(fallback, "DCSettingIndex")
		}
		return ac, dc, acOK || dcOK
	}
	acStandby, dcStandby, standbyOK := read(sleepSub, standbySet)
	acLid, dcLid, lidOK := read(buttonsSub, lidSet)
	if !standbyOK && !lidOK {
		return SleepStatus{}, ErrUnavailable
	}
	return SleepStatus{
		ACStandbySeconds: acStandby,
		DCStandbySeconds: dcStandby,
		ACLidAction:      acLid,
		DCLidAction:      dcLid,
		Known:            true,
	}, nil
}
