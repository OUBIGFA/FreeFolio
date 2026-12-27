"""Run the NSIS association hooks against a disposable, process-local HKCU."""

import ctypes
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest
import uuid


ROOT = Path(__file__).resolve().parents[2]


@unittest.skipUnless(sys.platform == "win32", "Windows installer")
class InstallerTests(unittest.TestCase):
    def test_open_with_paths(self):
        import _winapi
        import winreg

        cache = Path(os.environ["LOCALAPPDATA"]) / "mygo"
        compiler = shutil.which("makensis") or next(cache.glob("nsis-*/Bin/makensis.exe"), None)
        if not compiler:
            self.skipTest("NSIS not installed or cached by MyGo")
        scratch = Path(os.environ.get("FREEFOLIO_TEST_TEMP", ROOT / "_temp" / "repository-tests"))
        scratch.mkdir(parents=True, exist_ok=True)
        temp = tempfile.TemporaryDirectory(dir=scratch)
        self.addCleanup(temp.cleanup)
        work = Path(temp.name).resolve()
        exe = work / "real folder" / "FreeFolio.exe"
        exe.parent.mkdir()
        exe.touch()
        link = work / "junction"
        _winapi.CreateJunction(str(exe.parent), str(link))
        other_link = work / "other junction"
        _winapi.CreateJunction(str(exe.parent), str(other_link))
        independent = work / "portable" / exe.name
        independent.parent.mkdir()
        independent.touch()
        key = "Software\\FreeFolioInstallerTest-" + uuid.uuid4().hex
        user = winreg.CreateKey(winreg.HKEY_CURRENT_USER, key)

        def remove_test_key():
            result = ctypes.windll.advapi32.RegDeleteTreeW(ctypes.c_void_p(winreg.HKEY_CURRENT_USER), key)
            self.assertEqual(result, 0)

        self.addCleanup(remove_test_key)
        self.addCleanup(user.Close)
        config = json.loads((ROOT / "mygo.json").read_text(encoding="utf-8"))
        script = work / "test.nsi"
        script.write_text(fr'''
Unicode true
RequestExecutionLevel user
SilentInstall silent
OutFile "test.exe"
!include "{ROOT / config['windows']['installerInclude']}"
Section
  System::Call 'advapi32::RegOpenKeyExW(p 0x80000001, w "{key}", i 0, i 0xF003F, *p .r8) i .r9'
  StrCmp $9 0 +2
  Abort
  System::Call 'advapi32::RegOverridePredefKey(p 0x80000001, p r8) i .r9'
  StrCmp $9 0 +2
  Abort
  StrCpy $INSTDIR "$EXEDIR\junction"
  !insertmacro customInit
  !insertmacro customInstall
SectionEnd
''', encoding="utf-8-sig")
        subprocess.run([compiler, "/V2", script], cwd=work, check=True)

        def put(path, value, name=""):
            with winreg.CreateKey(user, path) as entry:
                winreg.SetValueEx(entry, name, 0, winreg.REG_SZ, value)

        def command(progid):
            return rf"Software\Classes\{progid}\shell\open\command"

        def read(path, name=""):
            with winreg.OpenKey(user, path) as entry:
                return winreg.QueryValueEx(entry, name)[0]

        expected = f'"{exe}" "%1"'
        alias = f'"{link / exe.name}" "%1"'
        prior = work / "previous"
        handler = r"Applications\FreeFolio.exe"
        choice = r"Software\Microsoft\Windows\CurrentVersion\Explorer\FileExts\.excalidraw\UserChoice"
        put("Software\\Microsoft\\Windows\\CurrentVersion\\Uninstall\\" + config["identifier"],
            str(prior), "InstallLocation")
        put(choice, handler, "ProgId")
        put(command(handler), f'"{other_link / exe.name}" "%1"')
        put(command("markdown_auto_file"), f'"{independent}" "%1"')
        put(r"Software\Classes\.excalidraw", "excalidraw_auto_file")
        put(command("excalidraw_auto_file"), f'"{prior / exe.name}" "%1"')
        put(command("md_auto_file"), '"other.exe" "%1"')
        put(command("mdx_auto_file"), alias + " --custom")
        extensions = [ext for assoc in config["fileAssociations"] for ext in assoc["ext"]]
        for _ in range(2):
            for ext in extensions:
                put(command(config["identifier"] + "." + ext), alias)
            subprocess.run([work / "test.exe"], cwd=work, check=True, timeout=30)
            for ext in extensions:
                self.assertEqual(read(command(config["identifier"] + "." + ext)), expected)
            self.assertEqual(read(choice, "ProgId"), handler)
            self.assertEqual(read(command(handler)), expected)
            self.assertEqual(read(command("markdown_auto_file")), f'"{independent}" "%1"')
            self.assertEqual(read(r"Software\Classes\.excalidraw"), "excalidraw_auto_file")
            self.assertEqual(read(command("excalidraw_auto_file")), expected)
            self.assertEqual(read(command("md_auto_file")), '"other.exe" "%1"')
            self.assertEqual(read(command("mdx_auto_file")), alias + " --custom")
            with self.assertRaises(FileNotFoundError):
                read(command("mdz_auto_file"))

        # A move can leave Explorer pointing at the physical path of the old
        # installation while InstallLocation still names a junction.
        old_exe = work / "previous target" / exe.name
        old_exe.parent.mkdir()
        old_exe.touch()
        _winapi.CreateJunction(str(old_exe.parent), str(prior))
        put(command(handler), f'"{old_exe}" "%1"')
        put(command("excalidraw_auto_file"), f'"{old_exe}" "%1"')
        subprocess.run([work / "test.exe"], cwd=work, check=True, timeout=30)
        self.assertEqual(read(command(handler)), expected)
        self.assertEqual(read(command("excalidraw_auto_file")), expected)
        self.assertEqual(read(command("markdown_auto_file")), f'"{independent}" "%1"')
