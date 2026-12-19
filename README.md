# container-images

汎用のコンテナイメージを作り、GitHub Container Registry（GHCR）に公開する。イメージごとにディレクトリを分け、GitHub Actions が amd64 と arm64 のイメージを作る。

| イメージ | ディレクトリ | 何か |
| --- | --- | --- |
| `ghcr.io/hagevvashi-info/cucumber-ansible` | [cucumber-ansible/](cucumber-ansible/) | cucumber-js のステップから `ansible-playbook` を呼ぶシナリオを流す道具 |

## 決まり

- イメージに入れるのは道具だけ。使う側のシナリオ・設定・秘密は入れない。
- 版はすべて固定する（基のイメージは digest、言語のパッケージはロックファイル）。
- 使う側は、タグではなく digest で指定する。digest は Actions の実行の概要（Summary）に出る。
- `main` への push で `sha-<短いハッシュ>` と `main` のタグ、`<イメージ>/v<版>` のタグの push で `<版>` のタグを付けて置く。pull request では作るだけで置かない。

## イメージを足すとき

1. `<イメージ名>/Dockerfile` を作る。
2. `.github/workflows/cucumber-ansible.yml` を写して、名前と `paths`・`context`・`IMAGE` を変える。
3. 初めて置かれたら、パッケージの設定で公開にする（下の「初回だけ」）。

## 初回だけ：パッケージを公開にする

GHCR に初めて置いたパッケージは非公開になる。GitHub の organization の Packages からパッケージを開き、Package settings の Danger Zone の Change visibility で Public にする。

## ライセンス

[MIT](LICENSE)
