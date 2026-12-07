//go:build windows

package ocr

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"sotto/internal/ocr/pipeline"

	"golang.org/x/sys/windows"
)

// A thin, cgo-free wrapper over the ONNX Runtime C API. The project is
// built with CGO_ENABLED=0; the function table ABI is fixed to API 31.

const (
	ortAPIVersion = 31

	ortSlotGetErrorMessage                = 2
	ortSlotCreateEnv                      = 3
	ortSlotCreateSession                  = 7
	ortSlotRun                            = 9
	ortSlotCreateSessionOptions           = 10
	ortSlotSetGraphOptimizationLevel      = 23
	ortSlotSetIntraOpNumThreads           = 24
	ortSlotCreateRunOptions               = 39
	ortSlotRunOptionsSetTerminate         = 46
	ortSlotCreateTensorWithDataAsOrtValue = 49
	ortSlotGetTensorMutableData           = 51
	ortSlotGetTensorElementType           = 60
	ortSlotGetDimensionsCount             = 61
	ortSlotGetDimensions                  = 62
	ortSlotGetTensorShapeElementCount     = 64
	ortSlotGetTensorTypeAndShape          = 65
	ortSlotCreateCpuMemoryInfo            = 69
	ortSlotReleaseEnv                     = 92
	ortSlotReleaseStatus                  = 93
	ortSlotReleaseMemoryInfo              = 94
	ortSlotReleaseSession                 = 95
	ortSlotReleaseValue                   = 96
	ortSlotReleaseRunOptions              = 97
	ortSlotReleaseTensorTypeAndShape      = 99
	ortSlotReleaseSessionOptions          = 100
	ortSlotAddRunConfigEntry              = 165

	ortLoggingError     = 3
	ortOptimizeAll      = 99
	ortTensorFloat      = 1
	ortDeviceAllocator  = 0
	ortMemTypeDefault   = 0
	ortLoadLibraryFlags = 0x00000100 | 0x00001000 // DLL load dir + default dirs
)

type ortRuntime struct {
	lib     windows.Handle
	api     uintptr
	env     uintptr
	memInfo uintptr
}

// Like ppEngine, this cache is owned by the OCR admission gate.
var ortRT *ortRuntime

func sharedORT() (*ortRuntime, error) {
	if ortRT != nil {
		if ortRT.env != 0 {
			return ortRT, nil
		}
		// Only the DLL reference survived a previous failed unload.
		if err := unloadORT(windows.FreeLibrary); err != nil {
			return nil, err
		}
	}
	rt, err := loadORT()
	if err != nil {
		return nil, err
	}
	ortRT = rt
	return rt, nil
}

// Called under OCR admission after both sessions and their native calls finish.
func unloadORT(freeLibrary func(windows.Handle) error) error {
	rt := ortRT
	if rt == nil {
		return nil
	}
	if rt.env != 0 {
		rt.call(ortSlotReleaseMemoryInfo, rt.memInfo)
		rt.call(ortSlotReleaseEnv, rt.env)
		rt.memInfo, rt.env = 0, 0
	}
	if err := freeLibrary(rt.lib); err != nil {
		return fmt.Errorf("ocr: unload onnxruntime: %w", err)
	}
	ortRT = nil
	return nil
}

func loadORT() (*ortRuntime, error) {
	_, dll := ocrResourcePaths()
	if _, err := os.Stat(dll); err != nil {
		return nil, fmt.Errorf("ocr: stat %s: %w", dll, err)
	}
	h, err := windows.LoadLibraryEx(dll, 0, ortLoadLibraryFlags)
	if err != nil {
		// Older loaders reject the flag combination; the plain call
		// still resolves onnxruntime_providers_shared.dll when it sits
		// beside the executable or in the resource directory on PATH.
		h, err = windows.LoadLibrary(dll)
		if err != nil {
			return nil, fmt.Errorf("ocr: load onnxruntime: %w", err)
		}
	}
	proc, err := windows.GetProcAddress(h, "OrtGetApiBase")
	loaded := false
	defer func() {
		if !loaded {
			_ = windows.FreeLibrary(h)
		}
	}()
	if err != nil {
		return nil, fmt.Errorf("ocr: OrtGetApiBase: %w", err)
	}
	base, _, _ := syscall.SyscallN(proc)
	if base == 0 {
		return nil, fmt.Errorf("ocr: OrtGetApiBase returned nil")
	}
	// OrtApiBase is a struct of two function pointers; GetApi is first.
	getAPI := *(*uintptr)(native(base))
	api, _, _ := syscall.SyscallN(getAPI, ortAPIVersion)
	if api == 0 {
		return nil, fmt.Errorf("ocr: onnxruntime API %d unavailable", ortAPIVersion)
	}
	rt := &ortRuntime{lib: h, api: api}

	logid, _ := syscall.BytePtrFromString("sotto")
	var env uintptr
	if err := rt.check(rt.call(ortSlotCreateEnv, ortLoggingError,
		uintptr(unsafe.Pointer(logid)), uintptr(unsafe.Pointer(&env))), "CreateEnv"); err != nil {
		return nil, err
	}
	rt.env = env
	defer func() {
		if !loaded {
			rt.call(ortSlotReleaseEnv, env)
		}
	}()

	var mem uintptr
	if err := rt.check(rt.call(ortSlotCreateCpuMemoryInfo,
		ortDeviceAllocator, ortMemTypeDefault, uintptr(unsafe.Pointer(&mem))), "CreateCpuMemoryInfo"); err != nil {
		return nil, err
	}
	rt.memInfo = mem
	loaded = true
	return rt, nil
}

// ocrResourcePaths returns the model directory and runtime DLL path.
// MyGo merges both into ocr/ when packaging. A source checkout keeps
// the Windows models and architecture-specific DLLs separate.
func ocrResourcePaths() (modelDir, dll string) {
	if dir := os.Getenv("SOTTO_OCR_DIR"); dir != "" {
		return dir, filepath.Join(dir, "onnxruntime.dll")
	}
	var candidates []string
	if exe, err := os.Executable(); err == nil {
		base := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(base, "ocr"),
			filepath.Join(base, "resources", "windows", "ocr"))
	}
	if wd, err := os.Getwd(); err == nil {
		candidates = append(candidates,
			filepath.Join(wd, "resources", "windows", "ocr"),
			filepath.Join(wd, "ocr"))
	}
	for _, dir := range candidates {
		if windowsDir := filepath.Dir(dir); filepath.Base(windowsDir) == "windows" && filepath.Base(filepath.Dir(windowsDir)) == "resources" {
			platformDLL := filepath.Join(filepath.Dir(windowsDir), "windows-"+runtime.GOARCH, "ocr", "onnxruntime.dll")
			if _, err := os.Stat(platformDLL); err == nil {
				return dir, platformDLL
			}
		}
		dll := filepath.Join(dir, "onnxruntime.dll")
		if _, err := os.Stat(dll); err == nil {
			return dir, dll
		}
	}
	if len(candidates) > 0 {
		return candidates[0], filepath.Join(candidates[0], "onnxruntime.dll")
	}
	return ".", "onnxruntime.dll"
}

// Arguments may point to Go storage consumed by the synchronous native call.
//
//go:uintptrescapes
func (o *ortRuntime) call(slot int, args ...uintptr) uintptr {
	fn := *(*uintptr)(unsafe.Add(native(o.api), slot*8))
	r, _, _ := syscall.SyscallN(fn, args...)
	return r
}

// check turns a non-nil OrtStatus into an error and releases it.
func (o *ortRuntime) check(st uintptr, what string) error {
	if st == 0 {
		return nil
	}
	var msg string
	if p := o.call(ortSlotGetErrorMessage, st); p != 0 {
		msg = cString(p)
	}
	o.call(ortSlotReleaseStatus, st)
	return fmt.Errorf("ocr: onnxruntime %s: %s", what, msg)
}

type ortSession struct {
	rt          *ortRuntime
	ptr         uintptr
	inputName   string
	outputName  string
	shrinkArena bool
	mu          sync.Mutex
}

type ortSessionConfig struct {
	threads     int
	shrinkArena bool
}

func newORTSession(dir string, model modelSpec, config ortSessionConfig) (*ortSession, error) {
	if config.threads < 1 || config.threads > 16 {
		return nil, fmt.Errorf("ocr: invalid inference thread count: %d", config.threads)
	}
	rt, err := sharedORT()
	if err != nil {
		return nil, err
	}
	var opts uintptr
	if err := rt.check(rt.call(ortSlotCreateSessionOptions, uintptr(unsafe.Pointer(&opts))), "CreateSessionOptions"); err != nil {
		return nil, err
	}
	defer rt.call(ortSlotReleaseSessionOptions, opts)
	if err := rt.check(rt.call(ortSlotSetIntraOpNumThreads, opts, uintptr(config.threads)), "SetIntraOpNumThreads"); err != nil {
		return nil, err
	}
	if err := rt.check(rt.call(ortSlotSetGraphOptimizationLevel, opts, ortOptimizeAll), "SetGraphOptimizationLevel"); err != nil {
		return nil, err
	}
	path, err := syscall.UTF16PtrFromString(filepath.Join(dir, model.File))
	if err != nil {
		return nil, err
	}
	var sess uintptr
	if err := rt.check(rt.call(ortSlotCreateSession, rt.env, uintptr(unsafe.Pointer(path)), opts,
		uintptr(unsafe.Pointer(&sess))), "CreateSession"); err != nil {
		return nil, err
	}
	return &ortSession{
		rt: rt, ptr: sess, inputName: model.InputName, outputName: model.OutputName,
		shrinkArena: config.shrinkArena,
	}, nil
}

func (s *ortSession) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ptr != 0 {
		s.rt.call(ortSlotReleaseSession, s.ptr)
		s.ptr = 0
	}
	return nil
}

// Run lends the first native output to consume while holding the session lock.
// The consumer must not retain tensor storage or reenter this session.
func (s *ortSession) Run(ctx context.Context, inputTensor pipeline.Tensor, consume func(pipeline.Tensor) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	// A native output may alias caller-supplied input storage. Keep it alive
	// until the consumer and ReleaseValue have both finished.
	defer func() { runtime.KeepAlive(inputTensor) }()
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.ptr == 0 {
		return fmt.Errorf("ocr: session closed")
	}
	out, err := s.infer(ctx, inputTensor.Data, inputTensor.Shape)
	if out != 0 {
		defer s.rt.call(ortSlotReleaseValue, out)
	}
	if err != nil {
		return err
	}
	if out == 0 {
		return fmt.Errorf("ocr: missing output tensor")
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	var info uintptr
	if err := s.rt.check(s.rt.call(ortSlotGetTensorTypeAndShape, out,
		uintptr(unsafe.Pointer(&info))), "GetTensorTypeAndShape"); err != nil {
		return err
	}
	defer s.rt.call(ortSlotReleaseTensorTypeAndShape, info)
	var elementType int32
	if err := s.rt.check(s.rt.call(ortSlotGetTensorElementType, info,
		uintptr(unsafe.Pointer(&elementType))), "GetTensorElementType"); err != nil {
		return err
	}
	if elementType != ortTensorFloat {
		return fmt.Errorf("ocr: output is not float32")
	}

	var dimCount uintptr
	if err := s.rt.check(s.rt.call(ortSlotGetDimensionsCount, info,
		uintptr(unsafe.Pointer(&dimCount))), "GetDimensionsCount"); err != nil {
		return err
	}
	if dimCount == 0 || dimCount > 4 {
		return fmt.Errorf("ocr: invalid output rank %d", dimCount)
	}
	dims := make([]int64, dimCount)
	if dimCount > 0 {
		if err := s.rt.check(s.rt.call(ortSlotGetDimensions, info,
			uintptr(unsafe.Pointer(&dims[0])), dimCount), "GetDimensions"); err != nil {
			return err
		}
	}
	var count uintptr
	if err := s.rt.check(s.rt.call(ortSlotGetTensorShapeElementCount, info,
		uintptr(unsafe.Pointer(&count))), "GetTensorShapeElementCount"); err != nil {
		return err
	}
	expected, err := tensorElements(dims)
	if err != nil {
		return err
	}
	if count != uintptr(expected) {
		return fmt.Errorf("ocr: output shape/count mismatch")
	}
	var dataPtr uintptr
	if err := s.rt.check(s.rt.call(ortSlotGetTensorMutableData, out,
		uintptr(unsafe.Pointer(&dataPtr))), "GetTensorMutableData"); err != nil {
		return err
	}
	if dataPtr == 0 || dataPtr%4 != 0 {
		return fmt.Errorf("ocr: invalid output data pointer")
	}
	// The consumer finishes before ReleaseValue and before Close can acquire mu.
	data := unsafe.Slice((*float32)(native(dataPtr)), expected)
	err = consume(pipeline.Tensor{Data: data, Shape: dims})
	if canceled := ctx.Err(); canceled != nil {
		return canceled
	}
	return err
}

// infer releases the input OrtValue before output processing. Run keeps the
// underlying Go storage alive in case the native output aliases the input.
// The caller holds mu and owns any returned output, including on Run failure.
func (s *ortSession) infer(ctx context.Context, input []float32, shape []int64) (uintptr, error) {
	n, err := tensorElements(shape)
	if err != nil {
		return 0, err
	}
	if len(input) != n {
		return 0, fmt.Errorf("ocr: input shape/data mismatch")
	}
	var in uintptr
	if err := s.rt.check(s.rt.call(ortSlotCreateTensorWithDataAsOrtValue, s.rt.memInfo,
		uintptr(unsafe.Pointer(&input[0])), uintptr(len(input)*4),
		uintptr(unsafe.Pointer(&shape[0])), uintptr(len(shape)), ortTensorFloat,
		uintptr(unsafe.Pointer(&in))), "CreateTensor"); err != nil {
		return 0, err
	}
	defer s.rt.call(ortSlotReleaseValue, in)

	inName, err := syscall.BytePtrFromString(s.inputName)
	if err != nil {
		return 0, err
	}
	outName, err := syscall.BytePtrFromString(s.outputName)
	if err != nil {
		return 0, err
	}
	defer func() { runtime.KeepAlive(inName); runtime.KeepAlive(outName) }()
	inNames := []uintptr{uintptr(unsafe.Pointer(inName))}
	inputs := []uintptr{in}
	outNames := []uintptr{uintptr(unsafe.Pointer(outName))}
	outputs := [1]uintptr{}
	var options uintptr
	if err := s.rt.check(s.rt.call(ortSlotCreateRunOptions, uintptr(unsafe.Pointer(&options))), "CreateRunOptions"); err != nil {
		return 0, err
	}
	defer s.rt.call(ortSlotReleaseRunOptions, options)
	if s.shrinkArena {
		// Detection runs once per screenshot. Release its scratch space before
		// recognizing lines, which reuse their own session's arena.
		const key = "memory.enable_memory_arena_shrinkage\x00"
		const value = "cpu:0\x00"
		status := s.rt.call(ortSlotAddRunConfigEntry, options,
			uintptr(unsafe.Pointer(unsafe.StringData(key))), uintptr(unsafe.Pointer(unsafe.StringData(value))))
		if err := s.rt.check(status, "AddRunConfigEntry"); err != nil {
			return 0, err
		}
	}
	// API 31 permits SetTerminate from another thread. Each invocation has
	// separate options so a canceled request cannot poison the next one.
	err = withNativeCancellation(ctx, func() {
		if err := s.rt.check(s.rt.call(ortSlotRunOptionsSetTerminate, options), "RunOptionsSetTerminate"); err != nil {
			log.Printf("ocr: interrupt inference: %v", err)
		}
	}, func() error {
		return s.rt.check(s.rt.call(ortSlotRun, s.ptr, options,
			uintptr(unsafe.Pointer(&inNames[0])), uintptr(unsafe.Pointer(&inputs[0])), 1,
			uintptr(unsafe.Pointer(&outNames[0])), 1,
			uintptr(unsafe.Pointer(&outputs[0]))), "Run")
	})
	return outputs[0], err
}

// cString reads a NUL-terminated byte string owned by the DLL.
func cString(p uintptr) string {
	n := 0
	for n < 1<<20 {
		if *(*byte)(native(p + uintptr(n))) == 0 {
			break
		}
		n++
	}
	return string(unsafe.Slice((*byte)(native(p)), n))
}

// native turns an address the DLL handed back into a pointer Go can look
// through without an intermediate integer-to-pointer conversion.
func native(addr uintptr) unsafe.Pointer {
	return *(*unsafe.Pointer)(unsafe.Pointer(&addr))
}
