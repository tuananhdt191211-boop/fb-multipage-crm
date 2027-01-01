"""Local contract test with a synthetic tone, no model download."""
import os
from unittest.mock import Mock
import numpy as np
from fastapi.testclient import TestClient
from server import create_app


def test_bridge():
    token = "x" * 40
    os.environ["PAGEPILOT_OMNIVOICE_TOKEN"] = token
    model = Mock()
    model.generate.return_value = [0.2 * np.sin(np.arange(24000) * 0.1)]
    with TestClient(create_app(lambda: model)) as client:
        path = "/v1/audio/speech"
        data = dict(input="Sản phẩm mới", voice="female", language="vi")
        assert client.post(path, json=data).status_code == 401
        client.headers["authorization"] = "Bearer " + token
        for bad in [dict(input="a"*601), dict(voice="other"), dict(language="unknown"), dict(ref_audio="x")]:
            assert client.post(path, json={**data, **bad}).status_code == 400
        model.generate.assert_not_called()
        res = client.post(path, json=data)
        assert res.status_code == 200 and res.content.startswith(b"ID3")
        model.generate.assert_called_once_with(text=data["input"], language="vi", instruct="female")
        model.generate.return_value = [np.zeros(24000)]
        assert client.post(path, json=data).status_code == 502


if __name__ == "__main__":
    test_bridge()
    print("PASS OmniVoice bridge contract and MP3 encoding")
