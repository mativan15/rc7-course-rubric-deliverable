"""
Test Results Parser

This script parses test execution outputs to extract structured test results.

Input:
    - stdout_file: Path to the file containing standard output from test execution
    - stderr_file: Path to the file containing standard error from test execution

Output:
    - JSON file containing parsed test results with structure:
      {
          "tests": [
              {
                  "name": "test_name",
                  "status": "PASSED|FAILED|SKIPPED|ERROR"
              },
              ...
          ]
      }
"""

import dataclasses
import json
import sys
from enum import Enum
from pathlib import Path
from typing import List


class TestStatus(Enum):
    """The test status enum."""

    PASSED = 1
    FAILED = 2
    SKIPPED = 3
    ERROR = 4


@dataclasses.dataclass
class TestResult:
    """The test result dataclass."""

    name: str
    status: TestStatus

### DO NOT MODIFY THE CODE ABOVE ###
### Implement the parsing logic below ###

import re

_PER_TEST_BEGIN = "========== PER-TEST RESULTS"
_PER_TEST_END = "========== END PER-TEST RESULTS"
_LINE_RE = re.compile(r"^(PASS|FAIL|SKIP)\s+(\S+)(?:\s+(\[.*\]))?\s*$")


def _extract_per_test_block(text: str) -> str:
    i = text.find(_PER_TEST_BEGIN)
    if i < 0:
        return ""
    j = text.find(_PER_TEST_END, i)
    if j < 0:
        return text[i:]
    return text[i:j]


def _status_from_per_test_line(status_word: str, _note: str) -> TestStatus:
    if status_word == "PASS":
        return TestStatus.PASSED
    if status_word == "SKIP":
        return TestStatus.SKIPPED
    if status_word == "FAIL":
        return TestStatus.FAILED
    return TestStatus.ERROR


def _parse_per_test_block(block: str) -> List[TestResult]:
    results: List[TestResult] = []
    for raw in block.splitlines():
        line = raw.strip()
        if not line or line.startswith("(") or line.startswith("Tests with runner"):
            continue
        m = _LINE_RE.match(line)
        if not m:
            continue
        word, name, note = m.group(1), m.group(2), (m.group(3) or "")
        results.append(TestResult(name=name, status=_status_from_per_test_line(word, note)))
    return results


def _parse_go_test_json(stdout_content: str) -> List[TestResult]:
    state: dict[str, str] = {}
    for raw in stdout_content.splitlines():
        raw = raw.strip()
        if not raw or not raw.startswith("{"):
            continue
        try:
            obj = json.loads(raw)
        except json.JSONDecodeError:
            continue
        tst = obj.get("Test")
        act = obj.get("Action")
        if not tst or act not in ("pass", "fail", "skip"):
            continue
        state[tst] = act
    out: List[TestResult] = []
    for name, act in sorted(state.items()):
        if act == "pass":
            st = TestStatus.PASSED
        elif act == "skip":
            st = TestStatus.SKIPPED
        else:
            st = TestStatus.FAILED
        out.append(TestResult(name=name, status=st))
    return out


def parse_test_output(stdout_content: str, stderr_content: str) -> List[TestResult]:
    """
    Parse the test output content and extract test results.

    Args:
        stdout_content: Content of the stdout file
        stderr_content: Content of the stderr file

    Returns:
        List of TestResult objects

    Note to implementer:
        - Implement the parsing logic here
        - Use regular expressions or string parsing to extract test results
        - Create TestResult objects for each test found
    """
    for content in (stdout_content, stderr_content):
        block = _extract_per_test_block(content)
        if block:
            parsed = _parse_per_test_block(block)
            if parsed:
                return parsed
    return _parse_go_test_json(stdout_content)


### Implement the parsing logic above ###
### DO NOT MODIFY THE CODE BELOW ###


def export_to_json(results: List[TestResult], output_path: Path) -> None:
    """
    Export the test results to a JSON file.

    Args:
        results: List of TestResult objects
        output_path: Path to the output JSON file
    """
    json_results = {
        'tests': [
            {'name': result.name, 'status': result.status.name} for result in results
        ]
    }

    with open(output_path, 'w') as f:
        json.dump(json_results, f, indent=2)


def main(stdout_path: Path, stderr_path: Path, output_path: Path) -> None:
    """
    Main function to orchestrate the parsing process.

    Args:
        stdout_path: Path to the stdout file
        stderr_path: Path to the stderr file
        output_path: Path to the output JSON file
    """
    # Read input files
    with open(stdout_path) as f:
        stdout_content = f.read()
    with open(stderr_path) as f:
        stderr_content = f.read()

    # Parse test results
    results = parse_test_output(stdout_content, stderr_content)

    # Export to JSON
    export_to_json(results, output_path)


if __name__ == '__main__':
    if len(sys.argv) != 4:
        print('Usage: python parsing.py <stdout_file> <stderr_file> <output_json>')
        sys.exit(1)

    main(Path(sys.argv[1]), Path(sys.argv[2]), Path(sys.argv[3]))