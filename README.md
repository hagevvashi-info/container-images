# container-images

汎用のコンテナイメージを作り、GitHub Container Registry（GHCR）に公開する。イメージごとにディレクトリを分け、GitHub Actions が amd64 と arm64 のイメージを作る。

| イメージ | ディレクトリ | 何か |
| --- | --- | --- |
| `ghcr.io/hagevvashi-info/cucumber-ansible` | [cucumber-ansible/](cucumber-ansible/) | cucumber-js のステップから `ansible-playbook` を呼ぶシナリオと、リポジトリの静的な確かめ（Go・kustomize・ansible-lint）を流す道具 |
| `ghcr.io/hagevvashi-info/lease-lock` | [lease-lock/](lease-lock/) | Kubernetes の Lease 1 つを持ち主が 1 人だけの権利として取る・手放す・見張る道具と、Wake on LAN のマジックパケットを送る道具 |

## 決まり

- イメージに入れるのは道具だけ。使う側のシナリオ・設定・秘密・名前（名前空間・注記の接頭辞・機械の名前など）は入れず、引数で渡す。
- 使う側の勤務先などを特定できる名前は、ファイル・コミットのメッセージ・pull request に書かない。Actions の leak-check が確かめる（下の「漏えいの確かめ」）。
- 版はすべて固定する（基のイメージは digest、言語のパッケージはロックファイル）。
- 使う側は、タグではなく digest で指定する。digest は Actions の実行の概要（Summary）に出る。
- `main` への push で `sha-<短いハッシュ>` と `main` のタグ、`<イメージ>/v<版>` のタグの push で `<版>` のタグを付けて置く。pull request では作るだけで置かない。

## イメージを足すとき

1. `<イメージ名>/Dockerfile` を作る。
2. `.github/workflows/cucumber-ansible.yml` を写して、名前と `paths`・`context`・`IMAGE` を変える。
3. 初めて置かれたら、パッケージの設定で公開にする（下の「初回だけ」）。

## 初回だけ：パッケージを公開にする

GHCR に初めて置いたパッケージは非公開になる。GitHub の organization の Packages からパッケージを開き、Package settings の Danger Zone の Change visibility で Public にする。

## 漏えいの確かめ

[leak-check](.github/workflows/leak-check.yml) が、push と pull request のたびに、ファイル・コミットのメッセージ・pull request の題と本文に禁止の語が無いか確かめる。語はリポジトリに書かず、Actions の Secret `LEAK_CHECK_PATTERNS`（1 行に 1 つの拡張正規表現、大文字と小文字は区別しない）だけから渡す。当たったときも語や行の中身は出さず、ファイルと行の番号、コミットの短いハッシュだけを出す。Secret が無いと失敗する。

## ライセンス

[MIT](LICENSE)
