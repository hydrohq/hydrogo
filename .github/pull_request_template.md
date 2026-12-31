Before:

After:

How:

- [ ] I have signed the [CLA](https://github.com/hydrohq/hydrogo/blob/main/CLA.md) (the CLA bot asks on your first pull request)
- [ ] `go run ./tools/check -coverage` passes (Go, Admin SPA, and Client SDK coverage floors + anti-skip)
- [ ] New or changed production code includes tests (`go run ./tools/testguard -diff-base origin/main` passes)
- [ ] Admin UI changes were looked at in the browser (desktop and phone width)
- [ ] User-visible changes are in `CHANGELOG.md`
