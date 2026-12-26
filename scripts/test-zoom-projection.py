"""Render both overlay modes locally. No cluster or credentials required."""

import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path

import yaml


COMPONENT = "../../components/zoom-trigger"
SECRET = "coupler-gateway-secrets"


def render(overlay):
    return list(yaml.safe_load_all(subprocess.check_output(["kustomize", "build", overlay])))


def projection(resources):
    (secret,) = (
        obj for obj in resources
        if obj["kind"] == "ExternalSecret" and obj["metadata"]["name"] == SECRET
    )
    return secret["spec"]


def mapping(prop):
    return {
        "secretKey": prop.replace("_", "-"),
        "remoteRef": {
            "key": "secret/coupler", "property": prop,
            "conversionStrategy": "Default", "decodingStrategy": "None",
            "metadataPolicy": "None",
        },
    }


class ZoomProjection(unittest.TestCase):
    def test_opt_in_only_adds_the_pair(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = shutil.copytree(Path(__file__).resolve().parents[1] / "k8s", Path(tmp) / "k8s")
            for name in ("production", "staging"):
                with self.subTest(overlay=name):
                    overlay = root / "overlays" / name
                    path = overlay / "kustomization.yaml"
                    config = yaml.safe_load(path.read_text())
                    components = config.setdefault("components", [])
                    self.assertNotIn(COMPONENT, components)
                    expected = render(overlay)
                    spec = projection(expected)
                    self.assertEqual(spec["target"]["name"], SECRET)
                    self.assertFalse(spec.get("dataFrom"))
                    self.assertEqual(spec["data"], [mapping("janua_service_token")])

                    components.append(COMPONENT)
                    path.write_text(yaml.safe_dump(config))
                    spec["data"].extend([
                        mapping("zoom_webhook_secret_token"), mapping("nauta_service_token")
                    ])
                    self.assertEqual(render(overlay), expected)


if __name__ == "__main__":
    unittest.main()
