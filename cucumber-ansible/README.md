# cucumber-ansible

cucumber-js のステップから `ansible-playbook` を呼んでシナリオを流すための道具のイメージ。シナリオを 1 つずつ別のプロセス（Kubernetes なら別の Pod）で流すための一覧も出せる。

| 入っているもの | 版 | 固定のしかた |
| --- | --- | --- |
| Debian trixie と Node.js 24 | 公式の `node:24-trixie-slim` | Dockerfile の digest（amd64 と arm64 を含む索引） |
| cucumber-js（`@cucumber/cucumber`） | 13.3.0 | package.json・package-lock.json |
| Python 3 と Ansible（`ansible`） | 15.1.0（ansible-core 2.22.1） | requirements.txt |
| ssh・git | Debian のパッケージ | 固定していない（イメージを作ったときの Debian trixie の版） |

ユーザーは `node`（root ではない）。

## 使い方

コンテナの中で、cucumber-js のプロジェクト（`package.json` がある場所）に移ってから使う。

```bash
# すべてのシナリオを流す（引数は cucumber-js に渡る）
run-cucumber
# 1 つのシナリオだけ流す
run-cucumber features/example.feature:7
# シナリオ（Examples の行ごと）の一覧を「ファイル:行」の JSON の配列で出す（引数は cucumber-js に渡る）
list-scenarios --tags 'not @destructive'
```

- プロジェクトの `package.json` の `@cucumber/cucumber` は、イメージと同じ版（13.3.0）に固定する。違うと `run-cucumber` は流さずに止まる。
- ステップの定義が `import` する `@cucumber/cucumber` と、それを流す cucumber-js を同じものにするため、`run-cucumber` はイメージの `node_modules` をプロジェクトの `node_modules` としてつなぐ。プロジェクトにすでに `node_modules` のディレクトリがあると止まる。
- cucumber-js の設定ファイルに `paths` を書くと、`ファイル:行` を渡しても設定の分が足されるので、1 つずつ流すときは `paths` を書かない（既定の `features/` を使う）。
- Ansible は、誰でも書けるディレクトリにある `ansible.cfg` を読まない。プロジェクトはこのイメージのユーザー（`node`）で取り出す。
