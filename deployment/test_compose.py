"""Verify direct Docker Compose configuration using isolated fixtures."""

import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest


BASE_COMPOSE = Path(__file__).resolve().parent.parent / "docker-compose.yml"
ORIGINAL_NETWORK = "new-api-network"
SHARED_NETWORK = "canvas-newapi-link"


class ComposeConfigurationTests(unittest.TestCase):
    def test_direct_compose_discovers_the_optional_override(self):
        docker = shutil.which("docker")
        if docker is None:
            self.skipTest("Docker Compose is required")

        with tempfile.TemporaryDirectory(prefix="new-api-compose-test-") as temp_dir:
            directory = Path(temp_dir) / "owner's deploy directory"
            directory.mkdir()
            shutil.copyfile(BASE_COMPOSE, directory / BASE_COMPOSE.name)
            (directory / ".env").write_text(
                "POSTGRES_PASSWORD=compose-fixture\n"
                "REDIS_PASSWORD=compose-fixture\n"
                "SESSION_SECRET=compose-fixture\n",
                encoding="utf-8",
            )

            docker_config = Path(temp_dir) / "docker-config"
            docker_config.mkdir()
            # Docker Desktop can install the Compose plugin next to the CLI.
            if compose_binary := shutil.which("docker-compose"):
                (docker_config / "config.json").write_text(
                    json.dumps({"cliPluginsExtraDirs": [str(Path(compose_binary).parent)]}),
                    encoding="utf-8",
                )
            env = {
                key: os.environ[key]
                for key in ("PATH", "SystemRoot", "WINDIR")
                if key in os.environ
            }
            compose = [docker, "--config", str(docker_config), "compose"]
            subprocess_options = {
                "cwd": directory,
                "env": env,
                "capture_output": True,
                "text": True,
                "timeout": 15,
            }
            version = subprocess.run([*compose, "version", "--short"], **subprocess_options)
            if version.returncode != 0:
                self.skipTest("Docker Compose is unavailable with isolated configuration")

            command = [*compose, "config", "--format", "json"]
            standalone = subprocess.run(command, **subprocess_options)
            self.assertEqual(standalone.returncode, 0, standalone.stderr)
            standalone_config = json.loads(standalone.stdout)
            self.assertEqual(
                set(standalone_config["services"]["new-api"]["networks"]),
                {ORIGINAL_NETWORK},
            )
            self.assertNotIn(SHARED_NETWORK, standalone_config["networks"])

            (directory / "docker-compose.override.yml").write_text(
                "services:\n"
                "  new-api:\n"
                "    networks:\n"
                "      canvas-newapi-link:\n"
                "        aliases: [new-api-internal]\n"
                "networks:\n"
                "  canvas-newapi-link:\n"
                "    external: true\n",
                encoding="utf-8",
            )
            merged = subprocess.run(command, **subprocess_options)
            self.assertEqual(merged.returncode, 0, merged.stderr)
            merged_config = json.loads(merged.stdout)
            networks = merged_config["services"]["new-api"]["networks"]
            self.assertEqual(set(networks), {ORIGINAL_NETWORK, SHARED_NETWORK})
            self.assertEqual(networks[SHARED_NETWORK]["aliases"], ["new-api-internal"])
            self.assertTrue(merged_config["networks"][SHARED_NETWORK]["external"])
            for dependency in ("postgres", "redis"):
                self.assertEqual(
                    set(merged_config["services"][dependency]["networks"]),
                    {ORIGINAL_NETWORK},
                )
