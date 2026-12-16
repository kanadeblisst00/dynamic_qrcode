from __future__ import annotations

import gzip
import hashlib
import importlib.util
import io
import json
import tarfile
import tempfile
import threading
import unittest
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from unittest.mock import patch
from urllib.parse import parse_qs, urlsplit


SCRIPT = Path(__file__).parents[1] / "scripts" / "push_docker_save_by_digest.py"
SPEC = importlib.util.spec_from_file_location("digest_uploader", SCRIPT)
assert SPEC is not None and SPEC.loader is not None
digest_uploader = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(digest_uploader)


def add_bytes(archive: tarfile.TarFile, name: str, content: bytes) -> None:
    info = tarfile.TarInfo(name)
    info.size = len(content)
    archive.addfile(info, io.BytesIO(content))


def make_layer() -> bytes:
    stream = io.BytesIO()
    with tarfile.open(fileobj=stream, mode="w", format=tarfile.PAX_FORMAT) as archive:
        add_bytes(archive, "etc/release-test", b"real docker layer\n")
        add_bytes(archive, "app/" + "long-path-" * 20, b"PAX header regression\n")
        link = tarfile.TarInfo("release-link")
        link.type = tarfile.SYMTYPE
        link.linkname = "etc/release-test"
        archive.addfile(link)
        add_bytes(archive, "etc/.wh.removed", b"")
    return stream.getvalue()


def make_docker_save(
    path: Path, source_tag: str, *, compressed: bool = False,
    layer: bytes | None = None, stored_layer: bytes | None = None,
    diff_ids: list[str] | None = None, mixed: bool = False,
) -> bytes:
    layer = make_layer() if layer is None else layer
    diff_id = f"sha256:{hashlib.sha256(layer).hexdigest()}"
    if stored_layer is None:
        stored_layer = gzip.compress(layer, mtime=0) if compressed else layer
    layer_name = (
        f"blobs/sha256/{hashlib.sha256(stored_layer).hexdigest()}" if compressed
        else "layer/000/layer.tar"
    )
    layers = [layer_name, "layer/001/layer.tar"] if mixed else [layer_name]
    config = json.dumps(
        {"architecture": "amd64", "os": "linux", "rootfs": {
            "type": "layers", "diff_ids": diff_ids if diff_ids is not None else [diff_id] * len(layers),
        }},
        separators=(",", ":"),
    ).encode()
    config_name = f"{hashlib.sha256(config).hexdigest()}.json"
    manifest = json.dumps(
        [{"Config": config_name, "RepoTags": [source_tag], "Layers": layers}]
    ).encode()

    with tarfile.open(path, "w") as archive:
        add_bytes(archive, "manifest.json", manifest)
        add_bytes(archive, config_name, config)
        add_bytes(archive, layer_name, stored_layer)
        if mixed:
            add_bytes(archive, "layer/001/layer.tar", layer)
    return layer


class RegistryHandler(BaseHTTPRequestHandler):
    blobs: dict[str, bytes] = {}
    manifests: dict[str, bytes] = {}

    def log_message(self, format: str, *args: object) -> None:
        return

    def authenticated(self) -> bool:
        return self.headers.get("Authorization", "").startswith("Basic ")

    def do_HEAD(self) -> None:
        if not self.authenticated():
            self.send_response(401)
            self.end_headers()
            return
        digest = self.path.rsplit("/", 1)[-1]
        self.send_response(200 if digest in self.blobs else 404)
        self.end_headers()

    def do_GET(self) -> None:
        digest = self.path.rsplit("/", 1)[-1]
        content = (self.blobs if "/blobs/" in self.path else self.manifests).get(digest)
        self.send_response(200 if content is not None else 404)
        self.end_headers()
        if content is not None:
            self.wfile.write(content)

    def do_POST(self) -> None:
        if not self.authenticated():
            self.send_response(401)
            self.end_headers()
            return
        self.send_response(202)
        self.send_header("Location", "/upload/session-1")
        self.end_headers()

    def do_PUT(self) -> None:
        if not self.authenticated():
            self.send_response(401)
            self.end_headers()
            return
        size = int(self.headers.get("Content-Length", "0"))
        content = self.rfile.read(size)
        parsed = urlsplit(self.path)
        if parsed.path.startswith("/upload/"):
            digest = parse_qs(parsed.query)["digest"][0]
            self.blobs[digest] = content
            self.send_response(201)
            self.send_header("Docker-Content-Digest", digest)
            self.end_headers()
            return

        digest = parsed.path.rsplit("/", 1)[-1]
        self.manifests[digest] = content
        self.send_response(201)
        self.send_header("Docker-Content-Digest", digest)
        self.end_headers()


class DigestUploaderTest(unittest.TestCase):
    def setUp(self) -> None:
        RegistryHandler.blobs = {}
        RegistryHandler.manifests = {}

    def test_prepare_image_compresses_layers_and_builds_schema_v2_manifest(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            archive = root / "image.tar"
            source_tag = "local-build:v1.1.0-amd64"
            original_layer = make_docker_save(archive, source_tag)
            output = root / "output"
            output.mkdir()

            blobs, manifest_bytes, manifest_digest = digest_uploader.prepare_image(
                archive, source_tag, output
            )
            manifest = json.loads(manifest_bytes)

            self.assertEqual(manifest["schemaVersion"], 2)
            self.assertEqual(len(manifest["layers"]), 1)
            self.assertEqual(gzip.decompress(blobs[1][0].read_bytes()), original_layer)
            with tarfile.open(fileobj=io.BytesIO(gzip.decompress(blobs[1][0].read_bytes())), mode="r:") as layer:
                self.assertEqual(layer.extractfile("etc/release-test").read(), b"real docker layer\n")
                self.assertTrue(layer.getmember("release-link").issym())
                self.assertEqual(layer.getmember("etc/.wh.removed").size, 0)
            self.assertEqual(manifest["layers"][0]["digest"], blobs[1][1])
            self.assertEqual(
                manifest_digest,
                f"sha256:{hashlib.sha256(manifest_bytes).hexdigest()}",
            )

    def test_precompressed_blob_is_preserved_without_double_gzip(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            layer = make_docker_save(root / "image.tar", "test:local", compressed=True)
            blobs, manifest_bytes, _ = digest_uploader.prepare_image(root / "image.tar", "test:local", root)
            blob = blobs[1][0].read_bytes()
            self.assertEqual(blob, gzip.compress(layer, mtime=0))
            self.assertEqual(gzip.decompress(blob), layer)
            self.assertEqual(json.loads(manifest_bytes)["layers"][0]["size"], len(blob))

    def test_mixed_compressed_and_raw_layers_match_config_diff_ids(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            original = make_docker_save(root / "image.tar", "test:local", compressed=True, mixed=True)
            blobs, manifest_bytes, _ = digest_uploader.prepare_image(root / "image.tar", "test:local", root)
            config = json.loads(blobs[0][0].read_bytes())
            self.assertEqual(len(json.loads(manifest_bytes)["layers"]), 2)
            for index, (path, _) in enumerate(blobs[1:]):
                raw = gzip.decompress(path.read_bytes())
                self.assertEqual(raw, original)
                self.assertEqual(config["rootfs"]["diff_ids"][index], "sha256:" + hashlib.sha256(raw).hexdigest())

    def assert_invalid_image(self, pattern: str, **kwargs: object) -> None:
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            make_docker_save(root / "image.tar", "test:local", **kwargs)
            with self.assertRaisesRegex(ValueError, pattern):
                digest_uploader.prepare_image(root / "image.tar", "test:local", root)

    def test_rejects_wrong_diff_id(self) -> None:
        self.assert_invalid_image("DiffID 不一致", diff_ids=["sha256:" + "0" * 64])

    def test_rejects_wrong_diff_id_count(self) -> None:
        self.assert_invalid_image("DiffID 数量", diff_ids=[])

    def test_rejects_invalid_diff_id(self) -> None:
        self.assert_invalid_image("无效 DiffID", diff_ids=["sha256:bad"])

    def test_rejects_fake_tar_even_with_matching_diff_id(self) -> None:
        self.assert_invalid_image("tar", layer=b"synthetic docker layer\n")

    def test_rejects_nested_gzip(self) -> None:
        self.assert_invalid_image("DiffID 不一致", stored_layer=gzip.compress(gzip.compress(make_layer())))

    def test_rejects_truncated_gzip(self) -> None:
        self.assert_invalid_image("校验失败", stored_layer=gzip.compress(make_layer())[:-4])

    def test_rejects_bad_gzip_crc(self) -> None:
        blob = bytearray(gzip.compress(make_layer()))
        blob[-8] ^= 1
        self.assert_invalid_image("CRC", stored_layer=bytes(blob))

    def test_rejects_zstd_instead_of_mislabeling_as_gzip(self) -> None:
        self.assert_invalid_image("不支持 zstd", stored_layer=b"\x28\xb5\x2f\xfd" + b"x" * 100)

    def test_rejects_truncated_tar_body(self) -> None:
        self.assert_invalid_image("校验失败", layer=make_layer()[:512])

    def test_rejects_invalid_later_tar_header(self) -> None:
        layer = bytearray(make_layer())
        layer[1024:1536] = b"x" * 512
        self.assert_invalid_image("无效头部", layer=bytes(layer))

    def test_rejects_nonzero_trailing_data(self) -> None:
        self.assert_invalid_image("非零尾部", layer=make_layer() + b"x" * 512)

    def test_accepts_empty_tar_layer(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            make_docker_save(root / "image.tar", "test:local", layer=b"\0" * 1024)
            blobs, _, _ = digest_uploader.prepare_image(root / "image.tar", "test:local", root)
            self.assertEqual(gzip.decompress(blobs[1][0].read_bytes()), b"\0" * 1024)

    def test_raw_compression_is_deterministic(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            make_docker_save(root / "image.tar", "test:local")
            first = digest_uploader.prepare_image(root / "image.tar", "test:local", root)[2]
            second = digest_uploader.prepare_image(root / "image.tar", "test:local", root)[2]
            self.assertEqual(first, second)

    def test_rejects_cross_origin_auth_realm_before_sending_credentials(self) -> None:
        client = digest_uploader.RegistryClient("https://registry.example", "owner/image", "user", "token")
        with patch.object(client, "_connection") as connect:
            with self.assertRaisesRegex(digest_uploader.RegistryError, "跨源"):
                client._fetch_bearer_token('Bearer realm="https://other.example/token",service="registry"')
            connect.assert_not_called()

    def test_rejects_wrong_registry_blob_digest(self) -> None:
        client = digest_uploader.RegistryClient("https://registry.example", "owner/image", "user", "token")
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "blob"
            path.write_bytes(b"blob")
            responses = [(404, {}, b""), (202, {"location": "/upload/1"}, b""),
                         (201, {"docker-content-digest": "sha256:wrong"}, b"")]
            with patch.object(client, "request", side_effect=responses):
                with self.assertRaisesRegex(digest_uploader.RegistryError, "blob digest 不一致"):
                    client.upload_blob(path, "sha256:" + hashlib.sha256(b"blob").hexdigest())

    def test_registry_client_uploads_blobs_and_manifest_by_digest_only(self) -> None:
        server = ThreadingHTTPServer(("127.0.0.1", 0), RegistryHandler)
        thread = threading.Thread(target=server.serve_forever, daemon=True)
        thread.start()
        try:
            with tempfile.TemporaryDirectory() as directory:
                blob = Path(directory) / "blob"
                blob.write_bytes(b"blob-content")
                blob_digest = f"sha256:{hashlib.sha256(blob.read_bytes()).hexdigest()}"
                manifest = b'{"schemaVersion":2}'
                manifest_digest = f"sha256:{hashlib.sha256(manifest).hexdigest()}"
                client = digest_uploader.RegistryClient(
                    f"http://127.0.0.1:{server.server_port}",
                    "owner/image",
                    "user",
                    "token",
                )

                client.upload_blob(blob, blob_digest)
                client.upload_manifest(manifest, manifest_digest)

                self.assertEqual(RegistryHandler.blobs[blob_digest], b"blob-content")
                self.assertEqual(RegistryHandler.manifests[manifest_digest], manifest)
                self.assertNotIn("v1.1.0-amd64", RegistryHandler.manifests)
        finally:
            server.shutdown()
            server.server_close()
            thread.join(timeout=5)

    def test_registry_readback_checks_real_image_and_detects_corrupt_reused_blob(self) -> None:
        server = ThreadingHTTPServer(("127.0.0.1", 0), RegistryHandler)
        thread = threading.Thread(target=server.serve_forever, daemon=True)
        thread.start()
        try:
            with tempfile.TemporaryDirectory() as directory:
                root = Path(directory)
                make_docker_save(root / "image.tar", "test:local", compressed=True, mixed=True)
                blobs, manifest, digest = digest_uploader.prepare_image(root / "image.tar", "test:local", root)
                client = digest_uploader.RegistryClient(
                    f"http://127.0.0.1:{server.server_port}", "owner/image", "user", "token",
                )
                for path, blob_digest in blobs:
                    client.upload_blob(path, blob_digest)
                client.upload_manifest(manifest, digest)
                client.verify_image(manifest, digest, root)
                RegistryHandler.blobs[blobs[1][1]] = b"corrupt cached layer"
                # A successful HEAD/reuse must not hide a damaged stored blob.
                client.upload_blob(*blobs[1])
                with self.assertRaisesRegex(digest_uploader.RegistryError, "回读 blob"):
                    client.verify_image(manifest, digest, root)
                RegistryHandler.manifests[digest] = b"{}"
                with self.assertRaisesRegex(digest_uploader.RegistryError, "回读 manifest"):
                    client.verify_image(manifest, digest, root)
        finally:
            server.shutdown()
            server.server_close()
            thread.join(timeout=5)

    def test_prepare_image_rejects_wrong_architecture(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            archive = root / "image.tar"
            source_tag = "local-build:v1.1.0-amd64"
            make_docker_save(archive, source_tag)
            output = root / "output"
            output.mkdir()

            with self.assertRaisesRegex(ValueError, "期望 'arm64'"):
                digest_uploader.prepare_image(archive, source_tag, output, "arm64")


if __name__ == "__main__":
    unittest.main()
