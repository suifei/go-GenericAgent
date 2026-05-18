"""ljqCtrl — Python shim backed by the Go go-GenericAgent CLI.

No pywin32 required. All keyboard/mouse operations are delegated to
`go-GenericAgent ljqctrl <subcommand>`, which uses the Go implementation.

Public API surface matches the original ljqCtrl.py so existing code_run
snippets only need to change sys.path.append() to point at go-GenericAgent/memory/.

Unsupported (use vision_sop instead):
  FindBlock, GrabWindow, GetWRect
"""

import json
import os
import subprocess
import warnings

# ── Locate go-GenericAgent.exe ────────────────────────────────────────────────────

def _find_exe() -> str:
    """Return path to go-GenericAgent.exe: env-var → sibling dir → PATH fallback."""
    if v := os.environ.get("go-GenericAgent_EXE"):
        return v
    # go-GenericAgent/memory/ljqCtrl.py → go-GenericAgent/go-GenericAgent.exe (one level up)
    here = os.path.dirname(os.path.abspath(__file__))
    candidate = os.path.normpath(os.path.join(here, "..", "go-GenericAgent.exe"))
    if os.path.isfile(candidate):
        return candidate
    return "go-GenericAgent"  # rely on PATH

_EXE: str = _find_exe()

# ── Screen info (queried once at import time) ───────────────────────────────

def _load_info() -> dict:
    try:
        r = subprocess.run(
            [_EXE, "ljqctrl", "info"],
            capture_output=True, text=True, check=True,
        )
        return json.loads(r.stdout)
    except Exception as e:
        warnings.warn(f"ljqCtrl: could not query screen info from {_EXE!r}: {e}")
        return {"dpi_scale": 1.0, "screen_width": 1920, "screen_height": 1080}

_INFO: dict = _load_info()

dpi_scale: float = _INFO["dpi_scale"]
swidth: int      = _INFO["screen_width"]
sheight: int     = _INFO["screen_height"]
# Logical (DPI-scaled) dimensions
cwidth: int  = int(swidth  * dpi_scale)
cheight: int = int(sheight * dpi_scale)

# ── Internal helpers ────────────────────────────────────────────────────────

def _run(*args: str) -> None:
    """Execute `go-GenericAgent ljqctrl <args>`, raise on non-zero exit."""
    subprocess.run([_EXE, "ljqctrl"] + list(args), check=True)

# ── Public API ──────────────────────────────────────────────────────────────

def SetCursorPos(z) -> None:
    """Move cursor to physical coordinates z=(x, y)."""
    x, y = z
    _run("moveto", str(int(x)), str(int(y)))


def MouseDown() -> None:
    """Hold left mouse button down."""
    _run("mousedown")


def MouseUp() -> None:
    """Release left mouse button."""
    _run("mouseup")


def MouseClick(staytime: float = 0.05) -> None:
    """Press and release mouse button at current position."""
    stay_ms = max(1, int(staytime * 1000))
    _run("mouseclick", "--stay", str(stay_ms))


def MouseDClick(staytime: float = 0.05) -> None:
    """Double-click at current cursor position."""
    _run("dclick")


def Click(x=None, y=None) -> None:
    """Click at physical screen coordinates.

    Supports:
        Click(x, y)      – two separate ints
        Click((x, y))    – tuple form (y must be None)
    """
    if y is None:
        x, y = x  # unpack tuple form
    _run("click", str(int(x)), str(int(y)))


def Press(cmd, staytime: float = 0) -> None:
    """Simulate key combo.

    Examples:
        Press('ctrl+c')
        Press('win+d')
        Press('alt+f4')
        Press('escape')
        Press('ctrl+shift+esc')

    staytime: how long each key is held (seconds). Default 50 ms.
    """
    stay_ms = max(1, int(staytime * 1000)) if staytime else 50
    _run("press", str(cmd), "--stay", str(stay_ms))


def reload_info() -> None:
    """Re-query screen info. Call after DPI changes (e.g. plugging in a monitor)."""
    global dpi_scale, swidth, sheight, cwidth, cheight, _INFO
    _INFO    = _load_info()
    dpi_scale = _INFO["dpi_scale"]
    swidth    = _INFO["screen_width"]
    sheight   = _INFO["screen_height"]
    cwidth    = int(swidth  * dpi_scale)
    cheight   = int(sheight * dpi_scale)


# Aliases matching original ljqCtrl.py
click = Click
press = Press

# ── Not implemented — use vision_sop / ui_detect instead ───────────────────

def GrabWindow(hwnd: int):
    raise NotImplementedError(
        "GrabWindow is not available in the CLI-backed shim. "
        "Capture the screen with vision_sop tools instead."
    )


def FindBlock(fn, wrect=None, verbose=0, threshold=0.8):
    raise NotImplementedError(
        "FindBlock is not available in the CLI-backed shim. "
        "Use vision_sop / ui_detect for image-template matching."
    )


def GetWRect(sr: str):
    raise NotImplementedError(
        "GetWRect is not available in the CLI-backed shim."
    )
