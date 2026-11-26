package testenv

import "ws/internal/runtime"

func nativeSpod() bool { return runtime.NativeSpodSupported }

func setNativeSpod(on bool) { runtime.NativeSpodSupported = on }
