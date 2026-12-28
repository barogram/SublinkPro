import hashlib
import os
from pathlib import Path
import shlex
import subprocess
import tempfile
import unittest


INSTALLER = Path(__file__).resolve().parents[2] / "install-enhanced.sh"
INSTALL_FUNCTIONS = INSTALLER.read_text(encoding="utf-8").rsplit('\nmain "$@"', 1)[0]
BINARY = b"#!/bin/sh\necho enhanced-binary\n"


class InstallEnhancedTests(unittest.TestCase):
    def run_installer(self, root, *args, arch="x86_64", checksum=None, binary=BINARY):
        root = Path(root)
        for name in ("fixtures", "tmp", "bin", "data"):
            (root / name).mkdir(parents=True, exist_ok=True)
        asset = "sublinkPro-linux-arm64" if arch in {"aarch64", "arm64"} else "sublinkPro-linux-amd64"
        (root / "fixtures" / asset).write_bytes(binary)
        digest = checksum if checksum is not None else hashlib.sha256(binary).hexdigest()
        (root / "fixtures" / "SHA256SUMS").write_text(
            f"{digest}  {asset}\n{'0' * 64}  slprobe-linux-amd64\n",
            encoding="utf-8",
        )
        url_log = root / "urls.log"
        systemctl_log = root / "systemctl.log"
        service_file = root / "systemd" / "sublinkpro.service"

        script = INSTALL_FUNCTIONS + f"""
check_root() {{ :; }}
uname() {{
    case "$1" in
        -s) printf 'Linux\\n' ;;
        -m) printf '%s\\n' {shlex.quote(arch)} ;;
        *) printf 'Linux\\n' ;;
    esac
}}
curl() {{
    out=''
    url=''
    while [ "$#" -gt 0 ]; do
        case "$1" in
            --output|-o) out="$2"; shift 2 ;;
            --fail|--silent|--show-error|--location) shift ;;
            --connect-timeout|--max-time) shift 2 ;;
            *) url="$1"; shift ;;
        esac
    done
    printf '%s\\n' "$url" >> "$URL_LOG"
    case "$url" in
        */SHA256SUMS) cp "$FIXTURE_DIR/SHA256SUMS" "$out" ;;
        */{asset}) cp "$FIXTURE_DIR/{asset}" "$out" ;;
        *) return 22 ;;
    esac
}}
systemctl() {{
    printf '%s\\n' "$*" >> "$SYSTEMCTL_LOG"
    return 0
}}
INSTALL_DIR={shlex.quote(str(root / 'bin'))}
BINARY_PATH={shlex.quote(str(root / 'bin' / 'sublinkpro'))}
DATA_DIR={shlex.quote(str(root / 'data'))}
SERVICE_FILE={shlex.quote(str(service_file))}
main "$@"
"""
        env = os.environ | {
            "FIXTURE_DIR": str(root / "fixtures"),
            "URL_LOG": str(url_log),
            "SYSTEMCTL_LOG": str(systemctl_log),
            "TMPDIR": str(root / "tmp"),
        }
        result = subprocess.run(["sh", "-c", script, "install-enhanced.sh", *args], env=env, text=True,
                                capture_output=True, timeout=20)
        return result, root / "bin" / "sublinkpro", root / "data", service_file, url_log, systemctl_log

    def test_default_install_uses_pinned_release_and_preserves_existing_data(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            (root / "data" / "db").mkdir(parents=True)
            (root / "data" / "db" / "existing.db").write_text("keep", encoding="utf-8")
            result, binary, data_dir, service, url_log, systemctl_log = self.run_installer(tmp)
            self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
            self.assertEqual(binary.read_bytes(), BINARY)
            self.assertTrue(os.access(binary, os.X_OK))
            self.assertEqual((data_dir / "db" / "existing.db").read_text(encoding="utf-8"), "keep")
            for name in ("template", "logs", "backups"):
                self.assertTrue((data_dir / name).is_dir(), name)
            urls = url_log.read_text(encoding="utf-8").splitlines()
            self.assertEqual(
                urls,
                [
                    "https://github.com/barogram/SublinkPro/releases/download/v1.3.3-enhanced.4/SHA256SUMS",
                    "https://github.com/barogram/SublinkPro/releases/download/v1.3.3-enhanced.4/sublinkPro-linux-amd64",
                ],
            )
            service_text = service.read_text(encoding="utf-8")
            self.assertIn(f"ExecStart={binary}\n", service_text)
            self.assertIn(f"WorkingDirectory={data_dir}\n", service_text)
            self.assertIn("#Environment=SUBLINK_RESTORE_MODE=1", service_text)
            self.assertIn("restart sublinkpro", systemctl_log.read_text(encoding="utf-8"))
            self.assertEqual(list((root / "bin").glob(".sublinkpro-download.*")), [])

    def test_explicit_version_supports_arm64(self):
        with tempfile.TemporaryDirectory() as tmp:
            result, binary, _, _, url_log, _ = self.run_installer(
                tmp, "--version", "v1.3.3-enhanced.12", arch="aarch64"
            )
            self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
            self.assertEqual(binary.read_bytes(), BINARY)
            urls = url_log.read_text(encoding="utf-8").splitlines()
            self.assertTrue(all("v1.3.3-enhanced.12" in url for url in urls))
            self.assertTrue(urls[1].endswith("/sublinkPro-linux-arm64"))

    def test_checksum_mismatch_keeps_existing_binary_and_service(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            (root / "bin").mkdir(parents=True)
            (root / "bin" / "sublinkpro").write_bytes(b"old-binary")
            service = root / "systemd" / "sublinkpro.service"
            service.parent.mkdir(parents=True)
            service.write_text("custom service\n", encoding="utf-8")
            result, binary, _, service, _, _ = self.run_installer(tmp, checksum="f" * 64)
            self.assertNotEqual(result.returncode, 0)
            self.assertIn("校验失败", result.stdout + result.stderr)
            self.assertEqual(binary.read_bytes(), b"old-binary")
            self.assertEqual(service.read_text(encoding="utf-8"), "custom service\n")
            self.assertEqual(list((root / "bin").glob(".sublinkpro-download.*")), [])

    def test_existing_service_file_is_not_overwritten(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            service = root / "systemd" / "sublinkpro.service"
            service.parent.mkdir(parents=True)
            service.write_text("existing service\n", encoding="utf-8")
            result, binary, _, service, _, _ = self.run_installer(tmp)
            self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
            self.assertEqual(binary.read_bytes(), BINARY)
            self.assertEqual(service.read_text(encoding="utf-8"), "existing service\n")

    def test_unsupported_arch_and_invalid_version_fail_before_download(self):
        with tempfile.TemporaryDirectory() as tmp:
            result, _, _, _, url_log, _ = self.run_installer(tmp, arch="riscv64")
            self.assertEqual(result.returncode, 1)
            self.assertIn("不支持的 CPU 架构", result.stdout + result.stderr)
            self.assertFalse(url_log.exists())
        with tempfile.TemporaryDirectory() as tmp:
            result, _, _, _, url_log, _ = self.run_installer(tmp, "--version", "v1.3.3")
            self.assertEqual(result.returncode, 1)
            self.assertIn("版本标签格式不正确", result.stdout + result.stderr)
            self.assertFalse(url_log.exists())


if __name__ == "__main__":
    unittest.main()
