"""Exercise the public packager and extracted installer with a local Docker stand-in."""
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import tarfile
import tempfile
import unittest


ROOT = Path(__file__).resolve().parents[1]


class OfflineTest(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.work = Path(temp.name)
        self.source = self.work / "source"
        self.source.mkdir()
        for path in ("scripts/package-offline.sh", "deploy/offline", "LICENSE", "THIRD_PARTY_NOTICES.md"):
            src = ROOT / path
            dst = self.source / path
            if src.is_dir():
                shutil.copytree(src, dst)
            elif src.is_file():
                dst.parent.mkdir(exist_ok=True)
                shutil.copyfile(src, dst)
        (self.source / "VERSION").write_text("0.9.1\n")
        (self.source / "frontend").mkdir()
        (self.source / "frontend/Dockerfile").touch()
        migrations = self.source / "migrations/versioned"
        migrations.mkdir(parents=True)
        (migrations / "000006_base.up.sql").touch()
        (migrations / "000013_fixture.up.sql").touch()
        self.git("init", "-q")
        self.git("add", ".")
        self.commit_fixture()
        self.rev = self.git("rev-parse", "--short=12", "HEAD").strip()
        self.template = self.source / "deploy/offline/compose.yaml"
        self.redis, = re.findall(r"image: (redis:\S+)", self.template.read_text())
        self.log = self.work / "docker.log"
        self.env = dict(os.environ, PATH=f"{self.work}:{os.environ['PATH']}", DOCKER_LOG=str(self.log))
        self.env.pop("MILKU_OFFLINE_PLATFORM", None)
        docker = self.work / "docker"
        docker.write_text("""#!/usr/bin/env bash
set -eu
echo "$*" >> "$DOCKER_LOG"
case "$1 $2" in
    'image inspect')
        [[ "${!#}" != "${MISSING:-}" ]] || exit 1
        metadata="${PLATFORM:-linux/amd64} ${LAYERS:-sha256:abc}"
        if [[ "$*" == *'{{json .Config}}'* ]]; then
            metadata+=" ${ENTRYPOINT:-run}${CONFIG_DEFAULTS:-}"
        elif [[ "$*" == *'{{json .Config.Entrypoint}}'* ]]; then
            metadata+=" ${ENTRYPOINT:-run}"
        fi
        echo "$metadata" ;;
    'image save') while [[ "$1" != -o ]]; do shift; done; echo images > "$2" ;;
    'build '*|'pull '*|'tag '*) ;;
    'version --format') echo "${ENGINE:-linux/amd64}" ;;
    'compose version') echo 'Docker Compose version v2.40.3' ;;
    'image load') test -s images.tar ;;
    'compose -p')
        case "$*" in
            *' config --images') awk '$1 == "image:" {print $2}' compose.yaml ;;
            *' up '*) exit "${UP_STATUS:-0}" ;;
            *' exec -T postgres psql '*) echo "${DB_STATE:-13|f|3}" ;;
            *) exit 1 ;;
        esac ;;
    *) echo "unexpected docker $*" >&2; exit 1 ;;
esac
""")
        docker.chmod(0o755)

    def git(self, *args):
        return subprocess.check_output(["git", *args], cwd=self.source, text=True)

    def commit_fixture(self):
        self.git("-c", "user.name=test", "-c", "user.email=test@example.invalid",
                 "commit", "-qam", "fixture")

    def package(self, **env):
        return subprocess.run(["bash", "scripts/package-offline.sh", str(self.work / "out")],
                              cwd=self.source, env={**self.env, **env}, capture_output=True, text=True)

    def test_wrong_image_architecture_aborts_before_publishing(self):
        result = self.package(PLATFORM="linux/arm64")
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("linux/arm64", result.stderr)
        self.assertFalse(list((self.work / "out").glob("*.tar.gz")))

    def test_packager_rejects_an_unpinned_dependency_before_downloading(self):
        self.template.write_text(self.template.read_text().replace(self.redis, "redis:latest"))
        self.commit_fixture()
        result = self.package()
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("redis:latest", result.stderr)
        self.assertNotIn("pull ", self.log.read_text())

    def test_packager_rejects_unsupported_platform_before_calling_docker(self):
        result = self.package(MILKU_OFFLINE_PLATFORM="linux/386")
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("linux/386", result.stderr)
        self.assertFalse(self.log.exists())

    def unpack(self, arch="x86_64", **env):
        result = self.package(**env)
        self.assertEqual(result.returncode, 0, result.stderr)
        bundle = self.work / f"out/milku-0.9.1-linux-{arch}-validation.tar.gz"
        with tarfile.open(bundle) as archive:
            archive.extractall(self.work, filter="data")
        return self.work / bundle.name.removesuffix(".tar.gz")

    def run_installer(self, root, action, **env):
        return subprocess.run(["bash", str(root / "install.sh"), action], cwd=self.work,
                              env={**self.env, **env}, capture_output=True, text=True)

    def initialized(self):
        root = self.unpack()
        self.assertEqual(self.run_installer(root, "init").returncode, 0)
        self.log.write_text("")
        return root

    def test_arm64_package_installs_and_restarts_only_on_matching_engine(self):
        root = self.unpack("arm64", MILKU_OFFLINE_PLATFORM="linux/arm64", PLATFORM="linux/arm64")
        calls = self.log.read_text().splitlines()
        self.assertEqual(sum("build --platform linux/arm64 " in line for line in calls), 3)
        self.assertEqual(sum("pull --platform linux/arm64 " in line for line in calls), 2)
        self.assertEqual(sum(line.startswith("image inspect --platform linux/arm64 ") for line in calls), 5)
        self.assertTrue(any(line.startswith("image save --platform linux/arm64 ") for line in calls))
        self.assertIn("platform: linux/arm64", (root / "compose.yaml").read_text())
        self.assertEqual({line.split()[1] for line in (root / "images.lock").read_text().splitlines()},
                         {"linux/arm64"})

        self.assertEqual(self.run_installer(root, "init").returncode, 0)
        self.log.write_text("")
        result = self.run_installer(root, "install", ENGINE="linux/amd64")
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("linux/arm64", result.stderr)
        self.assertNotIn("image load", self.log.read_text())

        for action in ("install", "restart"):
            with self.subTest(action=action):
                self.log.write_text("")
                result = self.run_installer(root, action, ENGINE="linux/arm64", PLATFORM="linux/arm64")
                self.assertEqual(result.returncode, 0, result.stderr)
                calls = self.log.read_text()
                self.assertEqual(calls.count("image load"), int(action == "install"))
                self.assertIn("--pull never --no-build --wait", calls)

    def test_install_loads_once_and_restart_waits_without_pulling_or_building(self):
        root = self.initialized()
        before = (root / ".env").read_bytes()
        for action in ("install", "restart"):
            result = self.run_installer(root, action)
            self.assertEqual(result.returncode, 0, result.stderr)
            calls = self.log.read_text()
            self.assertEqual(calls.count("image load"), int(action == "install"))
            self.assertNotIn("pull ", calls.replace("--pull never", ""))
            self.assertNotIn("build ", calls.replace("--no-build", ""))
            up, = [line for line in calls.splitlines() if " up " in line]
            for option in ("--pull never", "--no-build", "--wait"):
                self.assertIn(option, up)
            self.assertEqual("--force-recreate" in up, action == "restart")
            self.assertEqual(before, (root / ".env").read_bytes())
            self.log.write_text("")

    def test_install_accepts_older_docker_config_defaults(self):
        result = self.run_installer(self.initialized(), "install",
                                    CONFIG_DEFAULTS=' {"Hostname":"","AttachStdin":false}')
        self.assertEqual(result.returncode, 0, result.stderr)

    def test_missing_or_replaced_images_block_restart_without_network_access(self):
        root = self.initialized()
        for change, message in (({"MISSING": self.redis}, self.redis),
                                ({"PLATFORM": "linux/arm64"}, "linux/arm64"),
                                ({"ENTRYPOINT": "other"}, "milku/frontend"),
                                ({"LAYERS": "sha256:bad"}, "milku/frontend")):
            with self.subTest(change=change):
                self.log.write_text("")
                result = self.run_installer(root, "restart", **change)
                self.assertNotEqual(result.returncode, 0)
                self.assertIn(message, result.stderr)
                self.assertNotIn(" up ", self.log.read_text())
                self.assertNotIn("pull ", self.log.read_text())

    def test_preflight_blocks_wrong_engine_and_corrupted_file_before_import(self):
        root = self.initialized()
        result = self.run_installer(root, "install", ENGINE="linux/arm64")
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("linux/arm64", result.stderr)
        (root / "images.tar").write_bytes(b"incomplete")
        result = self.run_installer(root, "install")
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("images.tar", result.stdout + result.stderr)
        self.assertNotIn("image load", self.log.read_text())

    def test_bad_encryption_key_is_rejected_before_import_even_with_shell_override(self):
        root = self.initialized()
        env = root / ".env"
        env.write_text(env.read_text().replace("SYSTEM_AES_KEY=", "SYSTEM_AES_KEY=short\n#"))
        result = self.run_installer(root, "install", SYSTEM_AES_KEY="a" * 32)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("SYSTEM_AES_KEY", result.stderr)
        self.assertNotIn("image load", self.log.read_text())

    def test_real_compose_resolves_only_local_services(self):
        if not shutil.which("docker") or subprocess.run(
            ["docker", "compose", "version"], capture_output=True
        ).returncode:
            self.skipTest("Docker Compose is unavailable")
        root = self.initialized()

        def resolve_services():
            environment = os.environ.copy()
            environment.pop("MILKU_DNS_SERVER", None)
            config = subprocess.check_output(
                ["docker", "compose", "-p", "milku-offline", "--env-file", ".env",
                 "-f", "compose.yaml", "config", "--format", "json"], cwd=root, env=environment
            )
            return json.loads(config)["services"]

        services = resolve_services()
        self.assertEqual(set(services), {"frontend", "app", "docreader", "postgres", "redis"})
        for name, service in services.items():
            self.assertEqual(service["platform"], "linux/amd64")
            self.assertEqual(service["pull_policy"], "never")
            self.assertEqual(service["dns"], ["127.0.0.1"])
            self.assertNotIn("build", service)
            self.assertIn("healthcheck", service)
            if name != "frontend":
                self.assertNotIn("ports", service)
        self.assertEqual(services["frontend"]["ports"][0]["host_ip"], "127.0.0.1")
        self.assertEqual(services["app"]["environment"]["DUCKDB_SKIP_EXTENSION_LOAD"], "1")
        for name in ("app", "docreader"):
            self.assertEqual(services[name]["environment"]["SSRF_DNS_WHITELIST_ONLY"], "true")
        env = root / ".env"
        env.write_text(env.read_text().replace("MILKU_DNS_SERVER=", "MILKU_DNS_SERVER=10.30.0.53"))
        for service in resolve_services().values():
            self.assertEqual(service["dns"], ["10.30.0.53"])

    def test_failed_health_check_propagates_and_points_to_service_logs(self):
        result = self.run_installer(self.initialized(), "install", UP_STATUS="1")
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("docker compose -p milku-offline", result.stderr)
        self.assertIn("logs", result.stderr)

    def test_healthy_services_still_require_current_schema_and_search_extensions(self):
        root = self.initialized()
        for state in ("12|f|3", "13|t|3", "13|f|2"):
            with self.subTest(state=state):
                result = self.run_installer(root, "install", DB_STATE=state)
                self.assertNotEqual(result.returncode, 0)
                self.assertIn("数据库", result.stderr)

    def test_init_keeps_secrets_private_and_never_replaces_them(self):
        root = self.unpack()
        result = self.run_installer(root, "init")
        self.assertEqual(result.returncode, 0, result.stderr)
        env = root / ".env"
        self.assertTrue(env.is_file())
        self.assertEqual(env.stat().st_mode & 0o777, 0o600)
        settings = dict(line.split("=", 1) for line in env.read_text().splitlines() if "=" in line)
        self.assertEqual(len(settings["SYSTEM_AES_KEY"]), 32)
        keys = ("DB_PASSWORD", "REDIS_PASSWORD", "SYSTEM_AES_KEY", "SYSTEM_SIGNING_KEY", "JWT_SECRET")
        self.assertEqual(len({settings[key] for key in keys}), 5)
        for key in keys:
            self.assertNotIn(settings[key], result.stdout + result.stderr)
        saved = env.read_bytes()
        self.run_installer(root, "init")
        self.assertEqual(saved, env.read_bytes())

    def test_package_contains_only_pinned_linux_images_and_offline_files(self):
        (self.source / ".env").write_text("DB_PASSWORD=secret\n")
        root = self.unpack()
        self.assertTrue({"README.md", "compose.yaml", "images.tar", "images.lock", "install.sh",
                         "VERSION", "REVISION", "SHA256SUMS", "LICENSE", "THIRD_PARTY_NOTICES.md"}
                        <= {p.name for p in root.iterdir()})
        self.assertFalse((root / ".env").exists())
        self.assertEqual((root / "REVISION").read_text().strip(), self.rev)
        lock = (root / "images.lock").read_text().splitlines()
        self.assertEqual(len(lock), 5)
        compose = (root / "compose.yaml").read_text()
        self.assertNotIn("latest", compose)
        self.assertNotIn("build:", compose)
        self.assertNotIn("wechatopenai/", compose)
        for service in ("app", "frontend", "docreader"):
            self.assertIn(f"milku/{service}:0.9.1-{self.rev}", compose)
        for line in lock:
            name, platform, _ = line.split()
            self.assertIn(name, compose)
            self.assertEqual(platform, "linux/amd64")
        subprocess.run(["sha256sum", "--check", "--quiet", "SHA256SUMS"], cwd=root, check=True)


if __name__ == "__main__":
    unittest.main()
