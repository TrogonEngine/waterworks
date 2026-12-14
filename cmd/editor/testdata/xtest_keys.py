import ctypes, sys, time
x11 = ctypes.CDLL("libX11.so.6"); xt = ctypes.CDLL("libXtst.so.6")
x11.XOpenDisplay.restype = ctypes.c_void_p
x11.XOpenDisplay.argtypes = [ctypes.c_char_p]
d = x11.XOpenDisplay(None)
if not d: sys.exit("no display")
x11.XStringToKeysym.restype = ctypes.c_ulong
x11.XStringToKeysym.argtypes = [ctypes.c_char_p]
x11.XKeysymToKeycode.argtypes = [ctypes.c_void_p, ctypes.c_ulong]
x11.XKeysymToKeycode.restype = ctypes.c_ubyte
xt.XTestFakeKeyEvent.argtypes = [ctypes.c_void_p, ctypes.c_uint, ctypes.c_int, ctypes.c_ulong]
xt.XTestFakeMotionEvent.argtypes = [ctypes.c_void_p, ctypes.c_int, ctypes.c_int, ctypes.c_int, ctypes.c_ulong]
x11.XFlush.argtypes=[ctypes.c_void_p]; x11.XSync.argtypes=[ctypes.c_void_p, ctypes.c_int]
def code(s): return x11.XKeysymToKeycode(d, x11.XStringToKeysym(s.encode()))
xt.XTestFakeMotionEvent(d, -1, 720, 450, 0); x11.XSync(d, 0); time.sleep(0.1)
for chord in sys.argv[1:]:
    keys = [code(k) for k in chord.split("+")]
    for k in keys: xt.XTestFakeKeyEvent(d, k, 1, 0); x11.XSync(d,0); time.sleep(0.03)
    for k in reversed(keys): xt.XTestFakeKeyEvent(d, k, 0, 0); x11.XSync(d,0); time.sleep(0.03)
    time.sleep(0.2)
x11.XSync(d, 0)
