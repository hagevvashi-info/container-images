// cucumber-js の message の出力（NDJSON）から、流す対象の pickle（Examples の行ごとのシナリオ）の「ファイル:行」を JSON の配列で出す。
// 行は、Examples の行から作られたものはその行、そうでなければシナリオの行。
// pickle の message は --tags などで外したシナリオの分も出る。流す対象は testCase の message がある pickle だけ。
import { readFileSync } from 'node:fs';

const lines = readFileSync(process.argv[2], 'utf8').split('\n').filter((l) => l.trim() !== '');
const lineOf = new Map(); // AST のノードの id → 行
const pickles = [];
const selected = new Set(); // testCase がある pickle の id
const visitScenario = (scenario) => {
  lineOf.set(scenario.id, scenario.location.line);
  for (const examples of scenario.examples || []) {
    for (const row of examples.tableBody || []) lineOf.set(row.id, row.location.line);
  }
};
for (const line of lines) {
  const m = JSON.parse(line);
  if (m.gherkinDocument && m.gherkinDocument.feature) {
    for (const child of m.gherkinDocument.feature.children) {
      if (child.scenario) visitScenario(child.scenario);
      for (const ruleChild of (child.rule && child.rule.children) || []) {
        if (ruleChild.scenario) visitScenario(ruleChild.scenario);
      }
    }
  }
  if (m.pickle) pickles.push(m.pickle);
  if (m.testCase) selected.add(m.testCase.pickleId);
}
const out = pickles.filter((p) => selected.has(p.id)).map((p) => {
  const ids = p.astNodeIds;
  const line = lineOf.get(ids[ids.length - 1]) ?? lineOf.get(ids[0]);
  return `${p.uri}:${line}`;
});
process.stdout.write(`${JSON.stringify(out)}\n`);
