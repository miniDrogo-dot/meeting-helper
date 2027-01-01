# Building

The Windows package is cross-built on Linux (Debian or Ubuntu). Go 1.24 or later, `gcc-mingw-w64-x86-64-posix`, `g++-mingw-w64-x86-64-posix`, CMake, Ninja, Python 3.

## 1. Model files in `assets/`

Not in the source tree. Release packages already contain them.

- `silero_vad.onnx`: `silero_vad_16k_op15.onnx` from the `silero-vad` 6.3 Python package.
- `campplus.onnx`: 3D-Speaker CAM++ zh-en common advanced. `scripts/export_campplus.py` turns the published PyTorch weights into ONNX and checks that both give the same numbers. Usage is at the top of the script.

## 2. The program

    ./build.sh dist/MeetingHelper

Writes `MeetingHelper.exe`, `onnxruntime.dll`, `sherpa-onnx-c-api.dll` and `assets/`.

## 3. llama.cpp

Source: `vendor/llama.cpp` inside the `llama-cpp-python` 0.3.38 source package. Apply `packaging/llama-server-exit.patch` first. Without it a MinGW build of `llama-server.exe` can hang when it exits.

    D='-D_WIN32_WINNT=0x0A00 -DTHREAD_POWER_THROTTLING_STATE=PROCESS_POWER_THROTTLING_STATE -DTHREAD_POWER_THROTTLING_CURRENT_VERSION=PROCESS_POWER_THROTTLING_CURRENT_VERSION -DTHREAD_POWER_THROTTLING_EXECUTION_SPEED=PROCESS_POWER_THROTTLING_EXECUTION_SPEED'
    cmake -G Ninja -B build -DCMAKE_BUILD_TYPE=Release -DCMAKE_SYSTEM_NAME=Windows -DCMAKE_SYSTEM_PROCESSOR=x86_64 \
      -DCMAKE_C_COMPILER=x86_64-w64-mingw32-gcc-posix -DCMAKE_CXX_COMPILER=x86_64-w64-mingw32-g++-posix \
      -DCMAKE_C_FLAGS="$D" -DCMAKE_CXX_FLAGS=-D_WIN32_WINNT=0x0A00 \
      -DBUILD_SHARED_LIBS=ON -DGGML_NATIVE=OFF -DGGML_BACKEND_DL=ON -DGGML_CPU_ALL_VARIANTS=ON -DGGML_OPENMP=OFF \
      -DLLAMA_BUILD_UI=OFF -DLLAMA_BUILD_MTMD=OFF -DLLAMA_OPENSSL=OFF
    ninja -C build llama-server ggml-cpu-x64 ggml-cpu-sse42 ggml-cpu-sandybridge ggml-cpu-haswell ggml-cpu-alderlake ggml-cpu-skylakex ggml-cpu-icelake ggml-cpu-zen4

Copy the results into `dist/MeetingHelper/llama/` together with `libstdc++-6.dll`, `libgcc_s_seh-1.dll` and `libwinpthread-1.dll` from MinGW. Add `licenses/` and `使用说明.html`.

## Tests

    go vet ./... && go test ./...

`-tags standin` builds a test version that takes captions from a stand-in HTTP service (`MH_ASR_URL`) so the whole program can be exercised without the large models. Never ship that build.
