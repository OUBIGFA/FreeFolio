# EdgeEver behavior reference

- Repository: https://github.com/tianma-if/edgeever
- Reviewed revision: `83849d7f44b25d43812a432300a2a94484b1489b`
- Upstream license: AGPL-3.0
- Use: observed navigation, preview lists, bulk organization, platform clipping, publishing copies, import and backup workflows

FreeFolio implements these behaviors independently in Go/MyGo and its existing browser extension. No EdgeEver source, tests, images, assets, build system or runtime is copied or distributed. This reference does not change FreeFolio's license or authorize treating AGPL code as MIT.

PicGo's documented local HTTP upload protocol is used without copying its implementation: https://picgo.github.io/PicGo-Doc/ . The user chooses an installed local uploader and explicitly triggers image publication.

Current scope and limitations: [navigation and workflows](../../docs/navigation-and-workflows.md).
