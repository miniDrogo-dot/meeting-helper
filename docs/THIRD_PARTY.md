# Third-party components / 第三方组件和许可证

None of these restricts commercial use. CC-BY-4.0 requires attribution, which this file and the Settings page give.
这些组件都不限制商用。CC-BY-4.0 要求署名，本文件和程序的设置页都写了出处。

## In the download / 压缩包里自带

| Component | Used for | Licence |
|---|---|---|
| [sherpa-onnx](https://github.com/k2-fsa/sherpa-onnx) 2.0.4 | speech, voice and VAD runtime | Apache-2.0 |
| [ONNX Runtime](https://github.com/microsoft/onnxruntime) | runs the ONNX models | MIT |
| [llama.cpp](https://github.com/ggml-org/llama.cpp) (from llama-cpp-python 0.3.38) | runs the language models | MIT |
| [malgo](https://github.com/gen2brain/malgo) 0.11.28, [miniaudio](https://miniaud.io) | microphone and computer sound | Unlicense; public domain or MIT-0 |
| [CAM++ zh-en](https://modelscope.cn/models/iic/speech_campplus_sv_zh_en_16k-common_advanced) from [3D-Speaker](https://github.com/modelscope/3D-Speaker) | tells voices apart | Apache-2.0 (converted to ONNX, weights unchanged) |
| [Silero VAD](https://github.com/snakers4/silero-vad) 6.3 | finds speech | MIT |
| Go standard library, golang.org/x/sys | program | BSD-3-Clause |
| MinGW-w64 and GCC runtime DLLs | needed by llama.cpp | ZPL-style / GPL-3.0 with the GCC Runtime Library Exception |
| [Flite](https://github.com/festvox/flite) voices | the self-test clip `selftest.wav` | BSD-style |

## Downloaded by the user inside the program / 用户在程序里自己下载

| Model | Used for | Licence |
|---|---|---|
| [Parakeet TDT 0.6B v2](https://huggingface.co/nvidia/parakeet-tdt-0.6b-v2) by NVIDIA, [int8 ONNX export](https://huggingface.co/csukuangfj/sherpa-onnx-nemo-parakeet-tdt-0.6b-v2-int8) | English speech to text | CC-BY-4.0 |
| [Hy-MT2 1.8B](https://huggingface.co/tencent/Hy-MT2-1.8B-GGUF) by Tencent | translation | Apache-2.0 |
| [Qwen3.5 4B](https://huggingface.co/unsloth/Qwen3.5-4B-GGUF) by Alibaba, GGUF by Unsloth | meeting analysis | Apache-2.0 |

Full texts are in `licenses/`.
