"""What aidevgen-bench.py reads from the computer, on Windows.

Everything comes from Windows' own functions, so it needs no packages. The
card is an NVIDIA one, read with nvidia-smi.
"""
import contextlib
import ctypes
import subprocess
from ctypes import wintypes

kernel32 = ctypes.WinDLL("kernel32", use_last_error=True)
kernel32.OpenProcess.restype = wintypes.HANDLE
kernel32.OpenProcess.argtypes = [wintypes.DWORD, wintypes.BOOL, wintypes.DWORD]
kernel32.CloseHandle.argtypes = [wintypes.HANDLE]


class MemoryStatus(ctypes.Structure):
    _fields_ = [("length", wintypes.DWORD), ("load", wintypes.DWORD)] + [
        (name, ctypes.c_ulonglong)
        for name in ("total", "available", "page_total", "page_available", "virtual_total", "virtual_available", "extended")
    ]


class ProcessMemory(ctypes.Structure):
    _fields_ = [("length", wintypes.DWORD), ("faults", wintypes.DWORD)] + [
        (name, ctypes.c_size_t)
        for name in ("peak_resident", "resident", "peak_paged", "paged", "peak_nonpaged", "nonpaged", "pagefile", "peak_pagefile")
    ]


FILETIME = ctypes.POINTER(wintypes.FILETIME)
kernel32.GlobalMemoryStatusEx.argtypes = [ctypes.POINTER(MemoryStatus)]
kernel32.K32GetProcessMemoryInfo.argtypes = [wintypes.HANDLE, ctypes.POINTER(ProcessMemory), wintypes.DWORD]
kernel32.GetProcessTimes.argtypes = [wintypes.HANDLE] + [FILETIME] * 4
kernel32.GetSystemTimes.argtypes = [FILETIME] * 3
kernel32.SetThreadExecutionState.argtypes = [wintypes.DWORD]


def check(ok):
    if not ok:
        raise ctypes.WinError(ctypes.get_last_error())


@contextlib.contextmanager
def process(pid):
    handle = kernel32.OpenProcess(0x1000, False, pid)  # PROCESS_QUERY_LIMITED_INFORMATION
    check(handle)
    try:
        yield handle
    finally:
        kernel32.CloseHandle(handle)


def seconds(t):
    return ((t.dwHighDateTime << 32) + t.dwLowDateTime) / 1e7


def available_kib():
    status = MemoryStatus(length=ctypes.sizeof(MemoryStatus))
    check(kernel32.GlobalMemoryStatusEx(ctypes.byref(status)))
    return status.available // 1024


def resident_kib(pid):
    memory = ProcessMemory(length=ctypes.sizeof(ProcessMemory))
    with process(pid) as handle:
        check(kernel32.K32GetProcessMemoryInfo(handle, ctypes.byref(memory), memory.length))
    return memory.resident // 1024


def busy_seconds():
    """Processor seconds everything has used since the computer started."""
    idle, kernel, user = wintypes.FILETIME(), wintypes.FILETIME(), wintypes.FILETIME()
    check(kernel32.GetSystemTimes(ctypes.byref(idle), ctypes.byref(kernel), ctypes.byref(user)))
    return seconds(kernel) - seconds(idle) + seconds(user)  # kernel counts idle time too


def process_seconds(pid):
    times = [wintypes.FILETIME() for _ in range(4)]
    with process(pid) as handle:
        check(kernel32.GetProcessTimes(handle, *map(ctypes.byref, times)))
    return seconds(times[2]) + seconds(times[3])


def card(field):
    """One of nvidia-smi's numbers for the first card, or 0 without one."""
    try:
        out = subprocess.run(["nvidia-smi", f"--query-gpu={field}", "--format=csv,noheader,nounits"],
                             capture_output=True, text=True, timeout=30).stdout
        return int(out.split()[0])
    except (OSError, ValueError, IndexError, subprocess.TimeoutExpired):
        return 0


def card_bytes():
    return card("memory.used") * 2**20


def card_busy():
    return card("utilization.gpu")


def stay_awake():
    """Keep Windows from sleeping until this program ends."""
    kernel32.SetThreadExecutionState(0x80000001)  # ES_CONTINUOUS | ES_SYSTEM_REQUIRED
