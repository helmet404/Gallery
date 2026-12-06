import os
from pathlib import Path

import numpy as np
import pytest
from fastapi.testclient import TestClient
from PIL import Image

os.environ.update({"AI_BACKEND": "dummy", "AI_TOKEN": "secret", "AI_FACES": "0", "AI_OCR": "0"})


@pytest.fixture(scope="module")
def client(tmp_path_factory):
    root = tmp_path_factory.mktemp("data")
    os.environ["AI_DATA_ROOT"] = str(root)
    from app import main  # import after env is set

    main.settings = main.Settings()
    for name, col in {"red.png": (220, 20, 20), "blue.png": (20, 40, 220), "dark.png": (5, 5, 5)}.items():
        Image.new("RGB", (300, 200), col).save(root / name)
    (root / "evil.txt").write_text("not an image")
    with TestClient(main.app) as c:
        c.headers["X-Internal-Token"] = "secret"
        yield c


def test_requires_token(client):
    r = client.post("/v1/embed/text", json={"text": "red"}, headers={"X-Internal-Token": "wrong"})
    assert r.status_code == 401


def test_health_is_open(client):
    assert client.get("/healthz", headers={"X-Internal-Token": ""}).json()["status"] == "ok"


def test_path_traversal_blocked(client):
    for p in ("../../etc/passwd", "/etc/passwd", "red.png/../../x"):
        assert client.post("/v1/analyze", json={"path": p}).status_code in (400, 404)


def test_bad_image(client):
    assert client.post("/v1/analyze", json={"path": "evil.txt"}).status_code == 422


def test_tags_and_embedding(client):
    r = client.post("/v1/analyze", json={"path": "red.png", "tasks": ["tags", "embed"]}).json()
    assert [t["name"] for t in r["tags"]][0] == "red"
    assert len(r["embedding"]) == 512 and set(r["ran"]) == {"tags", "embed"}
    assert abs(np.linalg.norm(r["embedding"]) - 1) < 1e-3


def test_semantic_ranking(client):
    q = np.array(client.post("/v1/embed/text", json={"text": "a red thing"}).json()["embedding"])
    red = np.array(client.post("/v1/analyze", json={"path": "red.png", "tasks": ["embed"]}).json()["embedding"])
    blue = np.array(client.post("/v1/analyze", json={"path": "blue.png", "tasks": ["embed"]}).json()["embedding"])
    assert q @ red > q @ blue + 0.3
