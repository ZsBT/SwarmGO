# Docker Swarm TUI: Project Guide

## Project Overview

A GO TUI that uses `/var/run/docker.sock` to manage docker swarm:

- nodes
- stacks
- services
- networks
- secrets
- configs

Tools: Go + Moby SDK + Bubble Tea

The application source is kept in `src/`

## Key notes

- The app itself needs no login; authentication data for external repositories is managed in Settings
- use external libs if needed
- no web UI for now
- shortcut keys activate with Alt; bracketed letters mark the Alt+key (no single-key shortcuts; Alt combos are unique per window and never collide with the menu; Alt+Q quits the app)
- use utf-8 icons
- navigation via TAB/SHIFT+TAB (groups), then arrow keys and their vim-like h, j, k, l keys equivalent. home/end, pgup, pgdown if relevant.
- during navigation, the currently selected item is slightly highlighted.
- Insert/Delete key to add/remove items
- tables auto-refresh on an interval unless a modal is open (Settings, default 10s, 0 disables)
- Process: build only, the human tests. This dev environment has no Docker and will not have any; Dockerfile skipped for now.

Update all MD files after each coding task (except bugfixes) if something relevant has changed.

## HLD

TUI with modal windows, configurable colors (default: grayscale).
Settings are saved in the docker swarm config named `swarmgo_settings`, preferable in JSON format.

The GO app reads and writes standard compose yaml files for each swarm stack. The stack name is derived from the yaml file.
E.g., a guestbook.yaml contains the services for the stack `guestbook` like we used `docker stack deploy`.

The available stacks are the yaml files in the directory defined in Settings.

Upon any change of a service or stack, write it back to the relevant compose file, then deploy the stack so the daemon converges to the file. Services without a compose file are updated directly.

On the main window (dashboard):
- menu on the top row left aligned: N[O]DES, S[T]ACKS, S[E]RVICES, [N]ETWORKS, SEC[R]ETS, [C]ONFIGS ; right aligned: SETTIN[G]S
- bracketed letter = Alt+that letter; each menu item opens its corresponding window.

### Features

#### Nodes window

- table-like layout
- one line per node, displays hostname,status,availability,manager status,engine version, labels
- green if available, yellow on paused, blue when drain, red if unavailable/error
- change availability: upon ENTER key on the current value, a list appears. by selecting one, another ENTER applies the new availability
- add/remove labels with Insert/Delete
- Alt+P promotes the selected node to manager, Alt+D demotes it to worker

#### Networks window
- filtered to the ones with the `overlay` driver only
- table-like layout: name, stack, driver, attachable (yes/no), subnet (which is the IPAM IPv4 subnet)
- on ENTER, a modal appears listing all attached services
- Insert key adds a network: prompt for a name, creates an attachable overlay network in swarm scope (daemon allocates the subnet)
- Delete key removes the selected network (with confirm)

#### Services window
- table-like layout, displaying: service name, image, sha, replicas, nodes; all table columns size to fit their contents; a service line is highlighted dark-on-light while actual and expected replica counts differ
- `/` opens a search box next to the title; from 3 characters the list filters on name, image, and nodes (ENTER keeps the filter, ESC clears it)
- replicas show the actual and expected count (e.g. 2/4). plus/minus keys increase/decrease the expected count by 1, applies immediately, except when global. ENTER on the replicas cell opens a count input. Scaling updates the service directly and writes back to the file, with no stack deploy. Global services show `glob` instead of a count.
- image cell shows the image without the SHA. Alt+I (or ENTER on the image item) opens a dialog where the user types the new image; confirming updates the service; any deploy warnings open in an info box
- sha cell contains the first 8 characters of the SHA of image
- nodes show which nodes the containers run on

##### Buttons in actions cell:
- Tasks: modal window appears that lists the timestamp, node, status, error
- Update: check the latest SHA of the image tag then pin the service to it, making sure it will be pulled; if already pinned to the latest SHA, force an update instead (equivalent to `docker service update --force`); applies to the selected service only, with no stack deploy and no file write-back
- Delete
- Advanced: change published ports and mounts
- FOLLOW: continuous log view like `docker service logs --tail=100 -f` (long lines wrap instead of cropping; ↑/↓ scroll, END follows, ESC closes)
- TAB reaches the row items image and replicas (←/→ to choose, ENTER to edit); rows still move with ↑/↓ while there; ENTER on a row opens Tasks
- Actions run via shortcuts on the selected service: Alt-K Tasks, Alt-U Update, Alt-L Delete, Alt-F Follow; Alt+I edits the image (no per-row buttons)

Rollback is deferred for now.

#### Stack window
- table-like layout. all available stacks listed: green if all services created, yellow if at least one service missing, highlighted dark-on-light if all services missing or the compose file fails to load. displays the actual and expected number of services (e.g. 10/12)
- [S]TART stack (Alt+S): deploy the selected stack (a yaml file) after the deploy confirmation
- STO[P] stack (Alt+P): removes all of its services
- E[D]IT stack (Alt+D): manual edit, call default external editor (or defined by env var EDITOR), then confirm to deploy after validation
- Guided edit (Alt+Z): semi-manual edit, selectable lists with helpers secrets, configs, networks and other sections where values are already known; fields cover entrypoint, command, OOM score (-1000…1000) and container labels besides image/replicas/mode; sections cover Limits (cpu/mem/pids), Update/Rollback policy (parallelism, order, ...), Restart policy, Healthcheck and Stop (signal, grace period) as validated KEY=value rows; INSERT on networks/secrets/configs opens a searchable modal adding any available entry to the service (networks offered are overlay only, plus any already attached in the file), INSERT on constraints offers node roles, hostnames, IDs, platforms and full node/engine label `key==value` pairs plus a custom-constraint item, and INSERT on Limits/Update/Rollback/Restart/Health/Stop offers the known keys with value hints, listing each fixed value (failure_action, order, ...) as its own immediately-inserted choice (rollback failure_action is pause|continue per the CLI reference); ↑/↓ or k/j move between fields and rows, TAB jumps to the save/cancel row and back; saving asks whether to deploy the stack now or only write the file; emptied lists are removed from the file instead of left as `[]`
- Bulk update (Alt+U): check every service in the stack for a newer image digest, confirm, and pin the outdated ones (direct updates, no stack deploy)
- ENTER: redirects to Services window, with its table filtered to this stack
- Deploy builds swarm specs from compose (services, networks, file-based secrets/configs); unsupported keys are listed as warnings, prune candidates are shown before confirming; services already matching the daemon are skipped (marked `=` in the plan) so untouched services never roll; updates carry the running image digest so a tag-only file never unpins services; tag-only images missing a daemon digest are resolved from the registry and pinned (lookup failures warn and deploy unpinned)
- Services edits and Secrets/Configs versioning trigger a full stack deploy automatically; guided edits ask first (Save only or Deploy); these auto-deploys never prune, only explicit Alt+S does

Alt shortcuts are unique per window and never collide with the menu — menu: O T E N R C G; stack actions: S P D Z U; service actions: K U L F; service image: I; node actions: P D; Q quits. P/D are reused per window (Stacks: stop/edit; Nodes: promote/demote). U updates in both windows: the selected service in Services, the whole stack in Stacks.

#### Secrets and Configs window (one window; Alt+R focuses secrets, Alt+C configs)

- add/delete/edit its items
- edit = recreate with versioning (name_vN), then update the affected stack/service
- values starting with @ are read from a file path
- the app's own swarmgo_settings config is hidden from this window

#### Settings window
- authentication data for external repositories
- stacks directory (location of the compose yaml files)
- color theme (default grayscale; also blue, green, red, purple, yellow, orange)
- table refresh interval in seconds (default 10, 0 disables)

## Build and run

- Build: `cd src && go build -o ../dist/swarmgo .`
- Docker build: `docker build -t swarmgo-builder .` once, then `docker run --rm -v "$PWD/src:/src" -v "$PWD/dist:/dist" swarmgo-builder` (runs gofmt, vet, test, then writes `dist/swarmgo`; pass `build`, `test`, or `vet` for one step; `-e GOOS=windows` builds `swarmgo.exe`)
- Run: `./dist/swarmgo` (needs `/var/run/docker.sock`; without Docker it shows an error state but stays usable for Settings defaults)
- Version: `./dist/swarmgo --version`
- Import docker logins: `./dist/swarmgo --import-docker-auths` (merges the `auths` section of `~/.docker/config.json` into Settings → Repositories; `--docker-config <path>` overrides the file)
- Tests: `cd src && go test ./...`
- Release: push a tag like `v0.1.25` (must match `src/version.go`) and the release workflow builds linux/amd64 and attaches it to a GitHub release

## Progress, current status

- [x] Nodes window
- [x] Settings window
- [x] Networks window
- [x] Services window
- [x] Stack window
- [x] Secrets and Configs window
