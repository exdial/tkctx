# tkctx website

Hugo source for the `tkctx` landing page.

## Requirements

- [Hugo](https://gohugo.io/) `0.164.0`.

The version is pinned in `mise.toml`. The website has no Node.js or npm dependency.

## Local development

From the `website/` directory, install the pinned tool and start Hugo:

```bash
mise install
mise exec -- hugo server
```

Hugo serves the site with live reload. All essential content and download links work without JavaScript.

## Production build

```bash
mise exec -- hugo --minify
```

The generated static site is written to `website/public/` when run from the repository root, or `public/` when run from this directory. No post-build processing is required.

## Deployment

`../.github/workflows/pages.yml` builds `website/` with Hugo and deploys `website/public/` through GitHub Pages Actions. The workflow receives the active Pages base URL from `actions/configure-pages`, so assets work both under `https://exdial.github.io/tkctx/` and on a future custom domain.

Configure the repository's Pages source as **GitHub Actions**. Pushing website changes to `main` then builds and deploys the site automatically.

## Dimension attribution

The visual design is based on [Dimension by HTML5 UP](https://html5up.net/dimension), adapted for `tkctx`. Dimension is available under the [Creative Commons Attribution 3.0 license](DIMENSION-LICENSE.txt). The original background image and selected visual ideas are retained; the original jQuery navigation, icon fonts, demo content, and unused assets are not included.

The `tkctx` source code remains licensed under the repository's [MIT License](../LICENSE).
