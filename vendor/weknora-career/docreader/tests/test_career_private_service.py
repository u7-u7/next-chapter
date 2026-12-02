"""Private transport process-control tests; no real data or model calls."""
import json
import os
import shutil
import socket
import ssl
import urllib.request
import subprocess
import sys
import tempfile
import threading
import time
import unittest
from unittest.mock import patch

from docreader import private_service as service


class PrivateServiceControlTest(unittest.TestCase):
    def slow_process(self, *args, **kwargs):
        # Use an actual isolated child process to prove kill/cleanup, rather
        # than treating a cancelled Future as proof that native work stopped.
        kwargs.pop("env", None)
        return self.real_popen([sys.executable, "-c", "import time; time.sleep(60)"], **kwargs)

    def setUp(self):
        self.directory = tempfile.TemporaryDirectory()
        self.addCleanup(self.directory.cleanup)
        self.state = service.State("synthetic-service-token", self.directory.name)
        self.real_popen = subprocess.Popen

    def test_hard_deadline_kills_actual_child_and_cleans_temporary_files(self):
        with patch.object(service.subprocess, "Popen", side_effect=self.slow_process), patch.object(service, "WORKER_SECONDS", 0.05):
            started = time.monotonic()
            result = self.state.run("deadline", "pdf", b"synthetic")
        self.assertEqual(result, {"code": "timeout"})
        self.assertLess(time.monotonic() - started, 2)
        self.assertEqual(os.listdir(self.directory.name), [])
        self.assertEqual(self.state.runs, {})

    def test_cancel_kills_actual_child_preserves_duplicate_fence_and_cleans(self):
        output = []
        with patch.object(service.subprocess, "Popen", side_effect=self.slow_process):
            worker = threading.Thread(target=lambda: output.append(self.state.run("active", "pdf", b"synthetic")))
            worker.start()
            deadline = time.monotonic() + 3
            while "active" not in self.state.runs and time.monotonic() < deadline:
                time.sleep(0.005)
            self.assertIn("active", self.state.runs)
            process = self.state.runs["active"]
            self.assertEqual(self.state.run("active", "pdf", b"duplicate"), {"code": "cancelled"})
            self.assertIs(self.state.runs["active"], process)
            self.assertTrue(self.state.cancel("active"))
            worker.join(timeout=3)
            self.assertFalse(worker.is_alive())
            self.assertIsNotNone(process.poll())
        self.assertEqual(output, [{"code": "cancelled"}])
        self.assertEqual(self.state.run("active", "pdf", b"retry"), {"code": "cancelled"})
        self.assertEqual(os.listdir(self.directory.name), [])

    def test_concurrency_pressure_fails_closed(self):
        self.assertTrue(self.state.slots.acquire(False))
        self.assertTrue(self.state.slots.acquire(False))
        try:
            self.assertEqual(self.state.run("busy", "pdf", b"synthetic"), {"code": "busy"})
            self.assertEqual(os.listdir(self.directory.name), [])
        finally:
            self.state.slots.release()
            self.state.slots.release()

    def test_worker_environment_does_not_inherit_credentials_or_original_name(self):
        observed = {}
        def inspect(*args, **kwargs):
            observed.update(kwargs["env"])
            self.assertNotIn("synthetic-original-name", " ".join(args[0]))
            return self.real_popen([sys.executable, "-c", "print('{\"ready\":true}')"], **kwargs)
        with patch.dict(os.environ, {"CAREER_PRIVATE_DOCREADER_TOKEN": "secret", "OPENAI_API_KEY": "secret", "HTTP_PROXY": "http://secret"}), patch.object(service.subprocess, "Popen", side_effect=inspect):
            self.assertEqual(self.state.run("environment", "health", b""), {"ready": True})
        self.assertNotIn("CAREER_PRIVATE_DOCREADER_TOKEN", observed)
        self.assertNotIn("OPENAI_API_KEY", observed)
        self.assertNotIn("HTTP_PROXY", observed)
        self.assertEqual(os.listdir(self.directory.name), [])

    def test_output_noise_is_file_bounded_and_never_returned(self):
        def noisy(*args, **kwargs):
            script = f"import resource,sys;resource.setrlimit(resource.RLIMIT_FSIZE,({service.MAX_RESPONSE},{service.MAX_RESPONSE}));sys.stdout.write('x'*{service.MAX_RESPONSE * 2})"
            return self.real_popen([sys.executable, "-c", script], **kwargs)
        with patch.object(service.subprocess, "Popen", side_effect=noisy):
            self.assertEqual(self.state.run("noise", "pdf", b"synthetic"), {"code": "resource_limit"})
        self.assertEqual(os.listdir(self.directory.name), [])

    def test_non_ascii_configured_token_fails_without_echoing_it(self):
        token = "synthetic-secret-" * 3 + "非ASCII"
        env = dict(os.environ, CAREER_PRIVATE_DOCREADER_TOKEN=token)
        process = subprocess.run([sys.executable, service.__file__, "--port", "0"], env=env, capture_output=True, timeout=3)
        self.assertNotEqual(process.returncode, 0)
        self.assertNotIn(token.encode(), process.stdout + process.stderr)
        self.assertIn(b"configuration is invalid", process.stderr)

    @unittest.skipUnless(shutil.which("openssl"), "openssl required for ephemeral TLS test certificate")
    def test_silent_tls_peer_cannot_block_accepting_another_authenticated_client(self):
        cert = os.path.join(self.directory.name, "synthetic-cert.pem")
        key = os.path.join(self.directory.name, "synthetic-key.pem")
        subprocess.run(["openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes", "-days", "1", "-subj", "/CN=localhost", "-addext", "subjectAltName=IP:127.0.0.1", "-keyout", key, "-out", cert], check=True, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        server = service.PrivateServer(("127.0.0.1", 0), service.Handler)
        server.state = self.state
        self.state.ready = True  # Transport-only fixture; native health is tested over real service in Go.
        server.tls_context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
        server.tls_context.load_cert_chain(cert, key)
        thread = threading.Thread(target=server.serve_forever)
        thread.start()
        silent = socket.create_connection(server.server_address)
        try:
            request = urllib.request.Request(f"https://127.0.0.1:{server.server_address[1]}/health", headers={"Authorization": "Bearer " + self.state.token})
            started = time.monotonic()
            with urllib.request.urlopen(request, context=ssl.create_default_context(cafile=cert), timeout=2) as response:
                self.assertEqual(json.load(response), {"service": service.SERVICE, "ready": True})
            self.assertLess(time.monotonic() - started, 2)
        finally:
            silent.close()
            server.shutdown()
            server.server_close()
            thread.join(timeout=2)


if __name__ == "__main__":
    unittest.main()
