!include "FileFunc.nsh"
!include "LogicLib.nsh"

; MyGo registers its ProgIDs before customInstall. Explorer groups handlers
; by executable path, so a junction and its target can appear as two apps.
; Keep UserChoice and the extension defaults intact, including defaults that
; still refer to Applications\FreeFolio.exe or an older *_auto_file.
Var FreeFolioPreviousDir
Var FreeFolioPreviousPath
Var FreeFolioOpenCommand
Var FreeFolioAssociationsChanged

!macro customInit
  ReadRegStr $FreeFolioPreviousDir HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\io.github.oubigfa.freefolio" "InstallLocation"
  ${If} $FreeFolioPreviousDir != ""
    StrCpy $2 "$FreeFolioPreviousDir\FreeFolio.exe"
    Call FreeFolioResolvePath
    StrCpy $FreeFolioPreviousPath $2
  ${EndIf}
!macroend

; Resolve a local executable to the same spelling Windows uses for its
; physical path. Keep the input on failure or for a non-drive path.
Function FreeFolioResolvePath
  ClearErrors
  FileOpen $3 "$2" r
  IfErrors done
  System::Call 'kernel32::GetFinalPathNameByHandleW(p r3, w .r4, i ${NSIS_MAX_STRLEN}, i 0) i .r5'
  FileClose $3
  ${If} $5 > 0
  ${AndIf} $5 < ${NSIS_MAX_STRLEN}
    ; Strip the \\?\ prefix from drive paths only.
    StrCpy $5 $4 1 5
    StrCmp $5 ":" 0 done
    StrCpy $2 $4 "" 4
  ${EndIf}
done:
FunctionEnd

; Only align the standard open command for this installation or the one
; being upgraded. Leave other executables, independent copies and flags alone.
Function FreeFolioAlignCommand
  ClearErrors
  ReadRegStr $1 HKCU "Software\Classes\$0\shell\open\command" ""
  IfErrors done
  StrCmp $1 $FreeFolioOpenCommand done
  StrCmp $1 '"$INSTDIR\FreeFolio.exe" "%1"' align
  ${If} $FreeFolioPreviousDir != ""
    StrCmp $1 '"$FreeFolioPreviousDir\FreeFolio.exe" "%1"' align
  ${EndIf}
  ; Remove the opening quote and the six trailing characters: " "%1"
  StrCpy $2 $1 -6 1
  StrCmp $1 '"$2" "%1"' 0 done
  ${GetFileName} "$2" $3
  StrCmp $3 "FreeFolio.exe" 0 done
  StrCpy $3 $2 2 1
  StrCmp $3 ":\" 0 done
  Call FreeFolioResolvePath
  StrCmp '"$2" "%1"' $FreeFolioOpenCommand align
  StrCmp $2 $FreeFolioPreviousPath 0 done
align:
  WriteRegStr HKCU "Software\Classes\$0\shell\open\command" "" $FreeFolioOpenCommand
  StrCpy $FreeFolioAssociationsChanged 1
done:
FunctionEnd

!macro FreeFolioAlignExtension ext
  StrCpy $0 "io.github.oubigfa.freefolio.${ext}"
  Call FreeFolioAlignCommand
  StrCpy $0 "${ext}_auto_file"
  Call FreeFolioAlignCommand
!macroend

!macro customInstall
  StrCpy $2 "$INSTDIR\FreeFolio.exe"
  Call FreeFolioResolvePath
  StrCpy $FreeFolioOpenCommand '"$2" "%1"'
  StrCpy $0 "Applications\FreeFolio.exe"
  Call FreeFolioAlignCommand
  !insertmacro FreeFolioAlignExtension md
  !insertmacro FreeFolioAlignExtension markdown
  !insertmacro FreeFolioAlignExtension mdx
  !insertmacro FreeFolioAlignExtension arcmd
  !insertmacro FreeFolioAlignExtension excalidraw
  !insertmacro FreeFolioAlignExtension mdz
  ${If} $FreeFolioAssociationsChanged == 1
    System::Call 'shell32::SHChangeNotify(i 0x08000000, i 0, p 0, p 0)'
  ${EndIf}

  ; Only in-app updates launch FreeFolio without the interactive finish page.
  ${GetParameters} $0
  ClearErrors
  ${GetOptions} $0 "/FREEFOLIOUPDATE" $1
  IfErrors freefolio_update_done
  Exec '"$INSTDIR\FreeFolio.exe"'
  freefolio_update_done:
!macroend
