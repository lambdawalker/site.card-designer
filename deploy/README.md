# Deployment with Infra Composer

The root launchers delegate to the exact `go.infra.composer/deploycli` version in
`deploy/go.mod`. `deploy.json` declares this website's inputs, artifacts, stack
identity, readiness check and resource purposes. Composer owns the terminal and
browser wizards, SSO, encrypted vault, state handling, saved-plan approvals,
GitHub configuration, and JSON/Markdown/HTML artifact reports.

The small `deploy/` adapter handles old flag aliases and offline record migration.
`deploy/cmd/assets` installs the drawing tools and website dependencies, builds
Svelte, and copies the shared template catalog into the backend. It has no AWS
or approval logic. The CLI builds and caches the Linux/ARM64 Lambda archive.

## Artifact descriptions

Select a resource in the tree or topology to see its purpose in **Artifact
details**. Reopening an environment loads the current descriptions from
`deploy.json` without a cloud operation. Generate a new report to include
the updated text in an export. Older reports keep their original descriptions.

When adding a resource, describe its role and how it connects to the rest of
the site in `ArtifactDescriptions`. Use its Pulumi logical name. For generated
files, `asset-*` covers the website build and a more specific prefix such as
`asset-assets/vector*` describes a family of files across builds. An exact
entry like `asset-index.html` takes precedence over prefixes.

## Run

Install Go 1.27.3 or later, Node **24**/npm, AWS CLI v2 and Pulumi CLI v3. Configure an AWS
IAM Identity Center profile with `aws configure sso`. Use GitHub CLI when setting
up Actions. Both launchers resolve the checkout from any working directory:

```sh
./deploy.sh --help
./deploy.sh --action build
./deploy.sh --action preview --environment dev
./deploy.sh --server
./deploy.sh --terminal
```

On Windows, replace `./deploy.sh` with `deploy.bat`. Plain terminal invocation
runs the shared deployment flow. In the browser, select an environment and
click its action card. Composer shows the target and a 20-second confirmation.
Routine confirmations use a 15-second timer. A complete settings form can
continue after 20 seconds. Editing pauses the settings timer.
On first browser launch, choose and confirm a new local vault password in the
website. If a local or legacy vault already exists, the website asks you to unlock
it instead. A mismatch or cancellation creates no vault. The separate Pulumi
stack passphrase is requested later; existing stacks require their original value.
Passwords and destructive apply decisions require explicit input. Routine
confirmation buttons take effect immediately when clicked.
CI has no countdown and requires `--action deploy --approve`.
Build, setup, preview, status and report do not apply the application stack.
Setup can authorize state-bucket creation and GitHub setup independently.

Each named deployment has one shared index and can host `dev`, `qa`, `prod`,
and custom environments. Set up the index before previewing a site environment.

## Standard shared index

Launch `./deploy.sh --server` or `deploy.bat --server` and select or create a
named deployment. Use the suggested name or a name such as `card-designer-otter`.
The name can be at most 35 characters, and the deployment and environment names
joined by a hyphen can be at most 50. In **Shared index**, choose **Preview and
deploy shared index**. Select the AWS account, region and state location, review
the preview, and approve the saved plan. Composer uses its bundled
`card-designer-discovery` Pulumi project. After the index passes verification,
use **New Environment** to set up and deploy the site in the same AWS account.

The index has a public HTTPS `/v1/environments` endpoint. When `GET /api/config`
returns HTTP 200 after a site deploy, Composer publishes that environment's
`siteUrl` to the directory. A mobile client can read the directory, select an
environment and use its URL to reach the API. The directory contains public
connection information. Publishing and retiring entries use IAM-authorized
routes. The site's generated CloudFront URL and custom hostname options both
work with discovery.

For an existing standalone installation, use a separate checkout, a new
deployment name, and a separate state prefix for the indexed deployment. Use a
distinct hostname or the generated CloudFront URL during cutover. Named
deployments use different stack names and records. Keep the previous revision
and its records available to operate the standalone stack until its data, users
and DNS have been migrated. See the
[Composer index guide](https://github.com/lambdawalker/go.infra.composer/blob/3933abb034d0ecbfcaa6e3c467badd8292bb3d28/deploycli/README.md#standard-shared-index).

## Browser workspace and reports

Composer reserves a local port for Card Designer on the first browser launch
and reuses it across restarts. The reservation is stored in
`~/.infra-composer/.ports/index.yaml`. If the port is busy, Composer warns and
uses a temporary port for that session. See the
[Composer browser port guide](https://github.com/lambdawalker/go.infra.composer/blob/3933abb034d0ecbfcaa6e3c467badd8292bb3d28/deploycli/README.md#browser-ports).

The browser workspace includes environment tabs, deployment history, before/after
resource details, relationship inspection and a multi-level 3D topology. Use
**New Environment** or **Open Environment** in the main menu to select the target;
switch tabs between operations. Creating a draft does not provision resources.
Saved inventories are shown as unchecked until Composer reads the selected stack.

The topology supports animated branch focus/collapse, sibling spacing controls,
viewport navigation, framing, dependency inspection, change filters and
per-artifact icon settings. AWS service colors and the glass transparency control
use the shared renderer, including its updated IAM and EventBridge artwork.
Card Designer's top-level Pulumi component owns the site, API, identity and
storage resources. Each existing resource carries an alias for its former
stack-root identity. On the first preview after upgrading an existing stack,
check that reparenting produces no resource deletions or replacements. Attachment
hints let older inventories display API, Cognito and IAM/Lambda relationships
even when dependency information is missing.

The wizard and HTML reports use the same icons in the artifact tree and
matching 3D models in **Topology**. Restart the updated wizard to see them in
saved inventories without redeploying. Generate a new report to update the
artwork in a standalone HTML file.

| Resource | How to recognize it |
| --- | --- |
| CloudFront distribution, origin access control and response headers policy | Globe, padlock and violet policy plaque |
| S3 public access block | Bucket with a padlocked lid |
| S3 encryption and versioning | Key or clock above an open bucket |
| S3 bucket policy | Green plaque with a bucket emblem |
| Individual S3 object | Green sheet with a folded corner |
| Cognito sign-in domain | Open ruby door with a user profile |

In **Topology**, the **web** bucket summarizes site uploads once it has at
least eight files. Expand its file count to browse 19 at a time. To inspect one
upload, enter its path in **Find artifact** and press Enter. **Changes only**
keeps the file summary visible when an upload changes. The wizard and newly
generated HTML reports use the recorded bucket relationship. Pulumi continues
to manage each file under the Card Designer component.

Use **Check drift**, or `./deploy.sh --action drift --environment dev`, to preview
a refresh of an existing stack without applying changes. Overview distinguishes
the latest successful deployment, failed attempt and drift results. Cached
inventory and recorded deployment success are not proof of current AWS health.

HTML artifact reports use the same topology and inspection workspace in a
self-contained file, including embedded artwork. Reports can be opened offline;
deployment actions, credentials and live AWS checks remain in the running wizard.
Generate a report with `./deploy.sh --action report --environment dev`, or download
a recorded report from Overview. Review reports before sharing their resource
metadata. The [Composer migration notes](../docs/deployment/composer-migration.md)
record the earlier deployment integration.

## Hostname and ownership

In the Settings of the shared index or an environment, open **Domain → Edit
domain settings**. **Enable custom domain** sets one public base domain for
the named deployment. Composer gives the index and each environment a separate
hostname. The site requests an ACM certificate for its Composer hostname and
attaches it to CloudFront.

The site also accepts an explicit website hostname, which takes precedence
over Composer's generated environment hostname. Leave **Website hostname**
at `none` to use the Composer hostname when enabled, or the generated CloudFront
URL otherwise.

Supply the **full website hostname**, for example `cards.example.com`; it is not
a base domain from which this application invents another hostname. Use `none`
for the generated CloudFront URL. The manifest's labeled fields are available in
both wizard interfaces:

| Flag | Value |
| --- | --- |
| `--dnsprovider` | `route53` or `cloudflare`; selected explicitly on first setup and saved per environment |
| `--domain` | Full hostname or `none` |
| `--zoneid` | Existing zone ID for the selected provider: Route 53 `Z...` or Cloudflare 32-character hexadecimal ID. With `none`, automatic TLS looks up Cloudflare zones and an existing ARN uses manual DNS |
| `--certificatearn` | Wizard default: `auto`. You can enter an issued ACM certificate ARN in us-east-1 in the deployment account or use `none` for the generated URL |

First-time browser setup shows **Public DNS provider** with **AWS Route 53** and
**Cloudflare** choices. The terminal offers the same choices. Select the provider serving your domain,
even if you registered it elsewhere. Route 53 creates the existing `site-dns`
alias; Cloudflare creates a DNS-only CNAME pointing at CloudFront. CloudFront
continues to handle HTTPS in either case.

For a custom hostname, leave **CloudFront TLS certificate** set to `auto`.
With Cloudflare, leave **DNS zone ID** set to `none` for lookup or enter an
explicit zone ID. With Route 53, enter the authoritative public zone ID.
The stack requests an
ACM certificate in us-east-1, creates its DNS validation CNAME and waits for
issuance before attaching it to CloudFront. Keep the validation record for ACM
renewal. The deployment identity needs ACM permissions in us-east-1 in addition
to its access to the selected DNS zone. The wizard prefills the saved certificate
setting for existing environments.

For Cloudflare-managed DNS, enter a zone-scoped API token with DNS Write access
in the browser's **Credentials** panel. Automatic zone lookup also needs Zone Read
for the same zone. Preview finds the closest active zone available to the token
and uses it for both ACM validation and the website record.
Composer stores the token in the encrypted local
vault and passes it to Pulumi. Terminal and CI runs can supply
`CLOUDFLARE_API_TOKEN` through the environment. Never put the token in `deploy.json`
or a command-line argument. Selecting Cloudflare does not require a token when
using manual DNS (an existing certificate ARN with `--zoneid none`) or the generated URL (`--domain none` and
`--zoneid none`). With the generated URL, `auto` resolves to `none` and
CloudFront supplies the certificate.

With manual DNS, supply an issued certificate covering the hostname and point
the hostname to the stack's CloudFront domain before expecting readiness. Pulumi
validates input structure before registering application resources.

The environment Pulumi project is `card-designer`. Composer names each stack
using the deployment slug and environment. The `deploymentIdentity` output
verifies the full deployment and environment name independently of the slug.
The Lambda reads Composer's `archive` config; the legacy archive path remains a
fallback for existing direct Pulumi users. CamelCase `certificateArn`/`zoneId`
and `project`/`environment` remain readable when the new keys are absent.
Explicit `none` clears an old hostname/certificate/zone value.
Older direct Pulumi configurations without `dnsprovider` retain Route 53.
Existing Composer environments without a saved DNS provider ask you to select it
on the next setup. Keep Route 53 and the existing zone to preserve that record.
Switching providers on an existing deployment changes the managed DNS resource;
review the delete/create plan and DNS delegation before applying.

## Builds and approval

Composer runs the asset builder before Lambda compilation. `dist/deploy/` holds
the Lambda ZIP and private build receipts. The fingerprint includes frontend and
drawing source, lockfiles, catalog, builder, Go dependencies/toolchain and
Node/npm versions. Cached files are reused only when their content digests match.
Use `--force-rebuild` to rebuild both outputs or `--action clean-cache` to clear
receipts. Each deployment still obtains a refreshed Pulumi preview.

The approval binds the saved plan, Lambda archive, source/configuration and
prepared website artifacts. A changed or missing file stops apply and requires a
fresh preview. Non-destructive plans use the shared approval timer. For
replacements or deletions, the terminal requires the stack name to be typed.
In the browser, review the warning and explicitly choose **Apply saved plan**.
Noninteractive deployment rejects destructive plans. Protected data, tokens and
user pool resources retain their existing protection settings.

After apply, Composer waits for `GET <siteUrl>/api/config` to return 200 before
publishing the environment URL. A failed or unfinished check leaves the applied
stack in place and reports that publication was skipped. `--action status`
reads allowlisted outputs; `--action report` produces scoped artifact evidence,
and `--refresh-report` requests supported read-only verification.

## Saved records and recovery

Composer registers named deployments under `~/.infra-composer/_deployments/`.
The deployment's settings, encrypted vaults and reports live under
`~/.infra-composer/<deployment>/`, with `shared/` for the index and
`environments/<environment>/` for each site stack. Repository `.deploy/` holds
the checkout binding, the bundled index program and temporary tooling.
Preserve each stack's state bucket, prefix and original Pulumi passphrase. The
vault encryption is bound to the file's path.

For recovery of standalone deployments, follow the
[standalone deployment guide](https://github.com/lambdawalker/site.card-designer/blob/53a94934686cf5ad79b7e2e4db6012ac674d8a02/deploy/README.md#saved-records-and-recovery)
from the previous revision. Its `migrate` command converts the original Card
Designer wizard's records to standalone Composer records.

To interrupt a deployment, choose **Stop wizard** in the browser or press
Ctrl+C in the launching terminal and wait for it to exit. A forced stop can
leave `workspace.lock` at the deployment root or `operation.lock` under
`environments/<environment>/`. Use the path in the error to identify the
blocked lock. Check the PID recorded in the file, if present, and verify that
the previous Composer and Pulumi processes have stopped. Remove only that lock
and run a fresh preview. Restore missing state through S3 version history or
Pulumi recovery.
The old revision and untouched original records are rollback material before
apply. After apply, review a fresh preview before changing tooling versions; cloud
changes are not transactional rollback. Back up new central records, local vault
and their passwords as well as the S3 state location.

The adapter accepts the previous positional actions and aliases: `preview`,
`deploy`, `build`, `status`, `recover` (status), `reconfigure` (setup with
reconfiguration), `--state`, `--noninteractive`, `--yes`, `--certificate-arn` and
`--zone-id`. New scripts should use the shared flags. Use
`--export-settings PATH` / `--import-settings PATH` for Composer's allowlisted
nonsecret interchange; legacy vaults are never imported as settings.

## GitHub Actions

`deploy.yml` calls the same launcher and pinned CLI, with protected environments
named `dev`, `qa`, and `prod`, OIDC and serialized environment deployments. The
wizard offers GitHub setup; skip it for local-only deployment, or run:

```sh
./deploy.sh --action github-setup --environment dev --github-role arn:aws:iam::ACCOUNT:role/EXISTING_DEPLOY_ROLE
```

This consumer uses the **existing role/provider** integration. The operator must
create/review the OIDC provider and a least-privilege deployment role first. Its
trust must constrain audience to `sts.amazonaws.com` and subject to
`repo:lambdawalker/site.card-designer:environment:dev` (matching the environment).
Scope the role to this environment's resources and state prefix, read access to
the shared index's state, and `execute-api:Invoke` on the index's `begin` and
`publish` routes for the selected environment. Composer verifies the index from
S3 and checks its endpoint before preparing the environment. The local operator
identity also needs the index's `retire` route for teardown.

| Environment variable/secret | Content |
| --- | --- |
| `BENCH_PROJECT`, `BENCH_ACCOUNT`, `BENCH_REGION` | Exact deployment identity |
| `BENCH_BACKEND` | Existing S3 state URL with dedicated prefix |
| `BENCH_ROLE_ARN` | Reviewed OIDC deployment role |
| `BENCH_ENVIRONMENT` | Matching environment, reconciled by Composer |
| `BENCH_DEPLOYMENT_RECORD` | JSON from `~/.infra-composer/_deployments/<deployment>.json` |
| `BENCH_INDEX_RECORD` | JSON from `~/.infra-composer/<deployment>/shared/index.json` after **Check index status** succeeds |
| `BENCH_DOMAIN_RECORD` | JSON from `~/.infra-composer/<deployment>/domain.json` when using Composer's Domain settings |
| `BENCH_DOMAIN`, `BENCH_CERTIFICATE_ARN`, `BENCH_ZONE_ID` | Explicit reviewed site settings. Use `auto` for managed TLS or `none` when a setting is inapplicable |
| `BENCH_DNS_PROVIDER` | `route53` or `cloudflare`; reconciled from the wizard's choice. Existing Actions environments without this variable keep Route 53 |
| `CLOUDFLARE_API_TOKEN` (secret) | Zone-scoped DNS token, required for Cloudflare-managed records |
| `PULUMI_CONFIG_PASSPHRASE` (secret) | Original stack passphrase |

For Cloudflare, add the token as a secret in the protected GitHub environment;
the local vault does not upload provider credentials to GitHub. The workflow
checks the token before running Pulumi when Cloudflare-managed DNS is selected.

Set the deployment and index record variables in each protected environment.
Copy the Composer domain record as well if one is configured. The runner
restores the records and Composer verifies the live index. Refresh the variables
after replacing the index or changing its target. Reconcile `BENCH_PROJECT` and
the other environment variables through the wizard for the new named deployment.
Run manual Preview first, review the report, then select Deploy.

## Verification and remaining acceptance

Run the Go tests/vet in `backend`, `deploy`, `infra`; build from the normal launcher;
run a second build to verify cache reuse. CI tests both POSIX and Windows launchers
from a different working directory and runs the existing browser rendering suite.
The migration tests cover preserved scopes/vaults, conflicting/incomplete records
and retry. Pulumi mocks check authentication, private storage and API contracts.

Live AWS acceptance is separate and has not been performed: verify HTTPS/DNS,
Cognito sign-in/out, two-user design isolation, save/reload, browser sample download,
read-only token access/revocation, portrait package caching, bucket privacy and JSON
API errors. See the [requirement matrix](../docs/deployment/composer-migration.md).
