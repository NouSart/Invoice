Set WshShell = CreateObject("WScript.Shell")
Root = CreateObject("Scripting.FileSystemObject").GetParentFolderName(WScript.ScriptFullName)
WshShell.CurrentDirectory = Root
WshShell.Run """" & Root & "\.venv\Scripts\pythonw.exe"" """ & Root & "\desktop.py""", 0, False
