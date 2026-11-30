"""The built exe through the SDK's fake host. Needs bin/hello.exe
(``python build.py --dev``); skipped without it."""

import os

import pytest

import autona_plugin as ap
from conftest import ROOT

EXE = os.path.join(ROOT, "bin", "hello.exe")

pytestmark = pytest.mark.skipif(not os.path.isfile(EXE), reason="run `python build.py --dev` first")


def run(tmp_path, **options):
    events = []
    result = ap.fake_run(ROOT, "hello", work=str(tmp_path / "work"),
                         on_event=events.append, **options)
    return result, events


def test_check_dev_passes():
    report = ap.check_folder(ROOT, dev=True)
    assert report["ok"], report
    assert report["describe"]["answer"]["id"] == "example.hello"


def test_hello_writes_the_greeting(tmp_path):
    result, events = run(tmp_path, params={"name": "Autona"}, locale="en")
    assert (result.state, result.exit_code) == ("done", 0), result.as_dict()
    assert result.rejected == []
    with open(os.path.join(result.folder, "out", "hello.txt"), encoding="utf-8") as file:
        assert file.read() == "Hello, Autona!\n"
    assert {"stage", "progress", "log", "done"} <= {event["type"] for event in events}


def test_a_cancel_ends_cancelled(tmp_path):
    result, _ = run(tmp_path, cancel_after=0.4)
    assert (result.state, result.exit_code) == ("cancelled", 130), result.as_dict()
