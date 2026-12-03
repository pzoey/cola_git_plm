#!/usr/bin/env python3
"""Refresh the case appendix from versioned case definitions. Offline only."""
import json
from pathlib import Path

root = Path(__file__).resolve().parents[1]
target = root.parent / '02_快速测试与实施说明.md'
marker = '<!-- GENERATED CASES -->'
manual = target.read_text().split(marker)[0]
cases = json.loads((root / 'profiles/test_cases.json').read_text())
tail_marker = '\n\n## 附录 A：'
original = target.read_text()
appendices = tail_marker + original.split(tail_marker, 1)[1] if tail_marker in original else ''
parts = [manual + marker + '\n\n']
for i, c in enumerate(cases, 1):
    parts.append(
        f"### {i:02d}. {c['case_id']} · {c['title']}\n\n"
        f"- 范围：{c['tier']}；场景：{c['scenario']}；操作者：{c['actor']}。\n"
        f"- 前置用例：{c['dependencies']}。准备：{c['prerequisites']}。\n"
        f"- 步骤：{c['steps']}\n"
        f"- 预期：{c['expected_result']}\n"
        f"- 核对：{c['db_checks']}；评估问题：{c['finding_ids']}。\n"
        f"- 本基线状态：{c['baseline_status']}；实际结果待执行。\n\n"
    )
target.write_text(''.join(parts).rstrip() + appendices.rstrip() + '\n')
print(f'Rendered {len(cases)} case definitions; no tests executed.')
