# Operations

Rules and catches for running, deploying, and upgrading stacks: general notes first, then one `## <stack>` section each.

## Breaking changes

Be bold: take the upgrade, breaking or not, and make it safe to undo.

- **Back up** when a change to state cannot be undone, such as a one-way migration. With the stack down, copy the data directory wholesale to `<path>.bak.<old version>`.
  Some data files are readable only by root or the container user (AdGuard's `AdGuardHome.yaml`, the `asp/` and `DataProtection-Keys/` keys in the *arr configs), so plain `cp` skips them. Copy as root with a one-off container: `docker run --rm -v <dir>:/src:ro -v <parent>:/dst alpine cp -a /src/. /dst/<name>.bak.<old version>`.
- **Monitor** the first start through the logs. Let migrations finish without restarting, then check the service works.
- **Revert** when it goes wrong: restore the previous files, copy the backup directory back over the data, and redeploy the old tag.
- **Dependency majors**: when other services depend on a service, take its major only if every dependent supports the new version; otherwise skip it. For example, Postgres stays on its current major until every app using it supports the next one.
- **Postgres majors**: a new major cannot read the old data folder, so move the data with a dump and restore:
  1. Stop the apps, then take a fresh dump with the old `*-dump` sidecar. Check that the dump ends with `PostgreSQL database dump complete`.
  2. `down` the stack. Move the data folder to `<path>.bak.<old version>`, and create an empty one owned by `999:999` with mode `700`.
  3. Start only the database. Wait for the second `ready to accept connections` log line: the health check passes while the first-time setup still runs.
  4. Copy the dump into a mounted folder and load it in the container with `psql -v ON_ERROR_STOP=1 --single-transaction -f <file>`. Do not pipe it through `docker exec -i`: in the treasury move to 18, the piped load stopped before the end of the dump and lost the constraints. Without one transaction, the load takes minutes instead of seconds.
  5. Start the rest of the stack.

  Move the `*-dump` sidecar to the new image in the same change. Postgres 18 and later keep the data in `<mount>/<major>/docker`, so mount the parent folder, `/var/lib/postgresql`.

## Deploys

- Atlas's Docker does not create a missing bind-mount source; `up` fails with `Bind mount failed: '<path>' does not exist`. On a first deploy, create every bind-mount directory first, with the owner the container needs.
- Atlas pulls from Docker Hub without signing in, and shares the 100-pulls-an-hour limit with the laptops on the same public IP. Parallel deploys hit it with `toomanyrequests`. Pull before you stop a stack. One refused image makes `compose pull` fail for the whole stack, images from other registries included, so pull those by name with `docker pull`. If the limit is hit, pull `mirror.gcr.io/<namespace>/<image>:<tag>` (`library/` for official images), check that its digest matches the Docker Hub API, tag it with the Docker Hub name, and run `up -d --pull never`.
- Keep each `.env` on Atlas readable only by its owner. The ACL that `/volume1/docker/` passes down gives `everyone` read access. After you create or replace a `.env`, run `/usr/syno/bin/synoacltool -del .env` (skip it when `ls -l` shows no `+`), then `chmod 600 .env`. Compose and Container Manager can still read it. To undo, run `synoacltool -enforce-inherit .env`. If someone applies the parent's permissions to its children in DSM, run the two commands again.

## Health checks

- Use `interval: 2m`. Docker 24 on Atlas writes the container state to disk after each check, and most of these writes force a full Btrfs commit, so short intervals keep the disks busy. Set the interval even when the check comes from the image.
- Do not go much slower for a service that Traefik routes to or that another service waits for. Docker 24 runs the first check only after one interval, and until it passes, Traefik does not route to the container and `service_healthy` dependents do not start. `start_interval`, which fixes this, needs Docker 25.

## adguard

- Runs on Atlas under the Compose project name `adguard-home`.
- AdGuard is Atlas's DNS server. While it restarts, Atlas cannot resolve names, and pulls for other stacks fail. When you deploy many stacks, deploy adguard last, or pull the images for the other stacks first.

## archive

- `getmeili/meilisearch`: pin to the version that Karakeep's own compose uses for the target Karakeep release. `MEILI_UPGRADE_DB` migrates `data.ms` on start, one-way ([Karakeep guide](https://github.com/karakeep-app/karakeep/blob/v0.35.0/docs/docs/06-administration/10-meilisearch-upgrade.md)).

## backup

- Zerobyte backs up six shares to B2 with restic, one job for each: `docker`, `homes`, `archive`, `library`, `forge` and `media`. The `media` job backs up only the folders in its include paths, because most of the media can be downloaded again. The jobs, retention, excludes and hooks live in Zerobyte, not in the repo; the user sets the `media` include paths.
- Manage Zerobyte through its API with `mise run zerobyte <METHOD> </api/v1 path> [JSON | -]`, such as `mise run zerobyte GET /backups`. The task loads `ZEROBYTE_API_KEY` from the git-ignored `.env` at the repo root; the spec is at `GET /openapi.json`. Pipe a body that holds a secret through stdin (`-`), and read secrets from their files, never into output. Zerobyte resolves an include path or exclude pattern that starts with `/` from the volume root, so give paths as `/snap/<path>`; a pattern without a leading `/` matches at any depth, as restic does; a pattern for `#recycle` must be `[#]recycle`, since a leading `#` is a comment.
- Each job reads a read-only btrfs snapshot of its share, which the `snapper` service makes. The pre-backup hook calls `POST http://snapper:9000/pre/<share>`: snapper deletes any snapshot left from a failed run, then snapshots `/volume1/<share>` to `/volume1/@backup-snapshots/<share>/snap`. The post-backup hook calls `POST /post/<share>`, which deletes it. Each hook sends `HOOK_SECRET` in the `X-Zerobyte-Hook-Secret` header. When the pre-hook fails, Zerobyte stops the backup; `docker logs snapper` shows why. After a DSM update, check the first backup run.
- snapper has `SYS_ADMIN`, an approved exception to the Docker lockdown: Atlas's kernel deletes a snapshot only with `SYS_ADMIN`. Do not give it more privilege, more mounts, or a network other than the internal `backup-hooks`.
- To back up one more share: add it to `shares` in `snapper/main.go` and as a read-only mount in `compose.yml`, create its folder in `/volume1/@backup-snapshots`, and add its volume and job through the API. Only a whole share can be snapshotted: a folder in a share is not a subvolume.
- First deploy: as root, create `/volume1/@backup-snapshots` with mode `700` and in it one folder for each share in `shares`. Zerobyte checks that a volume's folder exists before it calls the pre-hook. Create `data` and `restore` in the stack folder.
- `up` builds snapper on Atlas, which pulls `golang` from Docker Hub. On an upgrade, keep the Go version the same in `snapper/Dockerfile`, `snapper/go.mod` and `mise.toml`.
- The B2 key `zerobyte-atlas` (bucket `AtlasZero`) has no `deleteFiles`, so `forget --prune` only hides files (tested with restic 0.20.0), and the bucket's lifecycle rule deletes them 30 days later. Bucket usage drops only after that.
- forge, youtube and treasury each have a `*-dump` sidecar that runs `pg_dump` every hour into a dumps folder next to the database folder. Its health check fails when the dump is more than 2 hours old. The jobs exclude the raw Postgres folders, so a new Postgres needs a dump sidecar, and its raw folder must go in the `docker` job's excludes. Before the first deploy of a sidecar, create its dumps folder owned by `999:999`, then run `/usr/syno/bin/synoacltool -del <dir>` and `chmod 700 <dir>`, as for `.env`. To restore, start an empty database with the same image and load the dump as **Postgres majors** describes.
- Paths in the backups start with `/snapshots/<share>/snap/`. Zerobyte writes restores to `restore/` in the stack folder; copy the files into place from there.

## cloudflare

- Runs on Atlas under the Compose project name `cloudflare-tunnel`.

## dashboard

- Runs on Atlas under the Compose project name `dashboards`.

## firewall

- After a DSM or Container Manager update, check that the rule still applies: from a LAN host with a route to `172.16.0.0/12` via Atlas, a port that a container listens on must time out. Container IPs and ports change, so pick the target when you run the check: a container's IP from `docker --context atlas network inspect servicenet`, and a port it listens on from its `expose` in the repo. As a control, Atlas's SSH (port 22) on the network's gateway IP must connect; this shows that the route goes through Atlas. Synology wires `FORWARD` → `DEFAULT_FORWARD` → `DOCKER-USER`; if an update changes that, the rule can stop applying without an error.

## forge

- Atlas's kernel has no overlayfs and no iptables raw table, so dind needs `--storage-driver=btrfs` and `DOCKER_INSECURE_NO_IPTABLES_RAW=1`. Keep both on a dind upgrade.
- Job containers resolve only dotted names through dind's DNS, so the runner address and `cache.host` use `<container>.<network>`.
- `sagittarius-buildkit` builds images for release jobs on the `sagittarius-a` runner, at `tcp://10.250.0.20:1234`. Before the first start, run `buildkit-certs.sh` in the deployed folder. The files in `configs/buildkit/client/` go to a repo as the Actions secrets `BUILDKIT_CA`, `BUILDKIT_CERT` and `BUILDKIT_KEY`.
- The stack runs on Atlas and on sagittarius-a: deploy a change to both. Atlas's Compose 2.20 recreates a service when its `profiles` change.

## gateway

- The stack defines `servicenet`, which the other stacks join. Do not `down` it for an image change: `pull`, then `up -d`.

## media

- Jellyfin needs more inotify watches than DSM's limit of 8192. `tasks/raise_inotify_watches.sh` raises it to 131072. Add it in DSM Task Scheduler as a boot-up triggered task with user `root`, run it once, then restart `jellyfin`. Check: `docker --context atlas logs --since <start> jellyfin 2>&1 | grep -c "inotify watches"` prints `0`.
- Transmission's RPC does not answer for about 8 minutes after each start, while it loads its torrents. During that time Sonarr and Radarr log `Unable to connect to Transmission`. This is normal: wait, and do not restart it.
- Transmission uses a 128 MiB cache on Atlas. After a fresh setup, run `docker exec -u abc transmission sh -c 'export TR_AUTH="$USER:$PASS"; transmission-remote --authenv --cache 128 && transmission-remote --authenv -si'` on Atlas. Check that the maximum cache size is 128 MiB. To restore the default, use `--cache 4`. The saved value is `cache-size-mb` in `configs/transmission/settings.json`. The file can lag behind the live setting until the daemon exits.

## treasury

- `postgres`: stay on the major of the PostgreSQL client tools in the Sure image, now 18. Its `pg_dump` cannot read a newer server. Check the image, not the docs: the [Sure Docker docs](https://github.com/we-promise/sure/blob/v0.7.7-hotfix.1/docs/hosting/docker.md) at 0.7.7-hotfix.1 still say 17, but the image ships 18.7. A major change needs a dump and restore.
- `ghcr.io/we-promise/sure`: pin a release such as `0.7.7-hotfix.1`, not `stable`. Tags have no `v` prefix. Skip the `-alpha` pre-releases. Sure migrates the database on start, so back up `sure/postgres` first.
- Never change `SECRET_KEY_BASE` or the `ACTIVE_RECORD_ENCRYPTION_*` keys in `.env`. Data encrypted with old keys cannot be read. To replace leaked keys, follow Sure's [key rotation steps](https://github.com/we-promise/sure/blob/v0.7.7-hotfix.1/docs/hosting/encryption.md). A database backup is useful only with the keys and `SECRET_KEY_BASE` that were set when it was taken.
- To encrypt rows written without the keys: stop `sure-web` and `sure-worker`, run `bin/rails "security:backfill_encryption[100,1]"` (dry run), then `bin/rails "security:backfill_encryption[100,0]"`, then start them again ([Sure Docker docs](https://github.com/we-promise/sure/blob/v0.7.7-hotfix.1/docs/hosting/docker.md), "Encrypting data stored without encryption"). The report must show `"failed_count":0`.
- The first start builds the database, about 150 tables, and takes about 7 minutes on Atlas. Do not restart it. Until it finishes, `sure-web` logs nothing and `sure-worker` logs `relation ... does not exist` errors. When `/up` returns 200, restart `sure-worker` once.
