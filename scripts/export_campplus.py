"""Export the 3D-Speaker CAM++ voice model to ONNX.

Usage: python export_campplus.py campplus_cn_en_common.pt OUT.onnx

Needs torch, onnx, onnxruntime, numpy, and `speakerlab` from
https://github.com/modelscope/3D-Speaker on PYTHONPATH.
Weights: https://modelscope.cn/models/iic/speech_campplus_sv_zh_en_16k-common_advanced
"""
import sys

import numpy as np
import onnx
import onnxruntime
import torch
from speakerlab.models.campplus.DTDNN import CAMPPlus

weights, out = sys.argv[1:3]
model = CAMPPlus(feat_dim=80, embedding_size=192, memory_efficient=False)
model.load_state_dict(torch.load(weights, map_location="cpu", weights_only=True))
model.eval()
torch.onnx.export(
    model, (torch.randn(1, 300, 80),), out,
    input_names=["x"], output_names=["embedding"],
    dynamic_axes={"x": {0: "N", 1: "T"}, "embedding": {0: "N"}},
    opset_version=13, dynamo=False,
)

# sherpa-onnx reads these fields.
m = onnx.load(out)
for key, value in {
    "framework": "3d-speaker",
    "language": "Chinese-English",
    "url": "https://www.modelscope.cn/models/iic/speech_campplus_sv_zh_en_16k-common_advanced",
    "comment": "CAM++ zh-en common advanced, Apache-2.0, 3D-Speaker; ONNX export",
    "sample_rate": "16000",
    "output_dim": "192",
    "normalize_samples": "1",
    "feature_normalize_type": "global-mean",
}.items():
    prop = m.metadata_props.add()
    prop.key, prop.value = key, value
onnx.save(m, out)

session = onnxruntime.InferenceSession(out)
for frames in (100, 300, 777):
    x = torch.randn(1, frames, 80)
    diff = np.abs(session.run(None, {"x": x.numpy()})[0] - model(x).detach().numpy()).max()
    print(frames, "frames, largest difference", diff)
    assert diff < 1e-4
