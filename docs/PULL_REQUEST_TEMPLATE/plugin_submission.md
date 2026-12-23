<!-- For plugins listed on the website: docs/plugins/PUBLISHING.md -->

## Plugin

- Id and version:
- What it does, in one sentence:
- First submission, or what changed since the last version:

## Permissions

<!-- For each permission in plugin.yaml: what the plugin needs it for. -->

-

## Checklist

- [ ] I am the publisher, or work for them
- [ ] This changes only `website/registry/<id>.yaml`, and no version that was already there
- [ ] The release is in the repository that the file names, with its source
- [ ] That repository has my public key in `platypus-plugin.pub`
- [ ] `pnpm check:registry --base origin/main` passes
