# Changelog

## 0.1.0-1

### Features

- One package for ARM64 and x86-64: stopping or updating the app leaves the game servers running, and uninstalling it keeps the worlds unless you choose to delete them. ([0199776](https://github.com/ValentinDoche/GameServerManager-fygoos/commit/0199776))

### CI/CD

- The build checks every download and gives each program the version of the package. ([4fda9ee](https://github.com/ValentinDoche/GameServerManager-fygoos/commit/4fda9ee))
- The package scripts are tested as FygoOS runs them, including the upgrade, the uninstall and the rights of each user. ([3880328](https://github.com/ValentinDoche/GameServerManager-fygoos/commit/3880328))
- Releases are built and tested on x86-64, ARM64 and a real FygoOS, with a proof of origin. ([aed8979](https://github.com/ValentinDoche/GameServerManager-fygoos/commit/aed8979))
