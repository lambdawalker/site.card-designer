"""Restore nonsecret Composer records on a fresh Actions runner."""

import json
import os
from pathlib import Path
import re


def record(key):
    try:
        value = json.loads(os.environ.get(key, ""))
    except ValueError:
        raise SystemExit(f"Set {key} to the corresponding Composer JSON record") from None
    if not isinstance(value, dict):
        raise SystemExit(f"{key} must be a Composer JSON object")
    return value


def main():
    project = os.environ["DEPLOY_PROJECT"]
    if len(project) > 35 or not re.fullmatch(r"[a-z][a-z0-9]*(?:[.-][a-z0-9]+)*", project):
        raise SystemExit("BENCH_PROJECT must be the named Card Designer deployment")

    manifest = json.loads(Path("deploy.json").read_text(encoding="utf-8"))
    index_project = manifest["Feature"] + "-discovery"
    deployment = record("BENCH_DEPLOYMENT_RECORD")
    index = record("BENCH_INDEX_RECORD")
    if (
        deployment.get("Name") != project
        or deployment.get("Repository") != manifest["Repository"].lower()
        or deployment.get("PulumiProject") != manifest["PulumiProject"]
        or deployment.get("IndexProject") != index_project
    ):
        raise SystemExit("BENCH_DEPLOYMENT_RECORD does not match this deployment and repository")
    if (
        index.get("Deployment") != project
        or index.get("PulumiProject") != index_project
        or index.get("Account") != os.environ["AWS_ACCOUNT"]
        or index.get("Status") != "ready"
        or not index.get("URL")
    ):
        raise SystemExit("BENCH_INDEX_RECORD must be the ready shared index for this deployment and account")

    composer = Path.home() / ".infra-composer"
    destinations = {
        composer / "_deployments" / f"{project}.json": deployment,
        composer / project / "shared" / "index.json": index,
    }
    if os.environ.get("BENCH_DOMAIN_RECORD"):
        domain = record("BENCH_DOMAIN_RECORD")
        if domain.get("Version") != 1:
            raise SystemExit("BENCH_DOMAIN_RECORD must use Composer domain record version 1")
        destinations[composer / project / "domain.json"] = domain
        if domain.get("Provider") == "cloudflare" and not domain.get("Disabled"):
            with Path(os.environ["GITHUB_ENV"]).open("a", encoding="utf-8") as stream:
                stream.write("COMPOSER_CLOUDFLARE_DOMAIN=true\n")
    os.umask(0o077)
    for path, value in destinations.items():
        path.parent.mkdir(parents=True, exist_ok=True)
        with path.open("x", encoding="utf-8") as stream:
            json.dump(value, stream)
    # Composer checks the live stack identity, outputs and endpoint before taking action.


if __name__ == "__main__":
    main()
