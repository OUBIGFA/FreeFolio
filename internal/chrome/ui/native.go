// Package ui binds FreeFolio panels to retained MyGo elements.
package ui

import (
	s "github.com/egoist/mygo/style"
	n "github.com/egoist/mygo/ui"
	"math"
)

var Auto = float32(math.Inf(1))

type AccessInfo = n.AccessInfo
type Align = s.Alignment

const Alt = n.Alt
const AnchorBottom = s.AnchorBottom
const AnchorBottomEnd = s.AnchorBottomEnd
const AnchorBottomLeft = s.AnchorBottomLeft
const AnchorBottomRight = s.AnchorBottomRight
const AnchorBottomStart = s.AnchorBottomStart
const AnchorLeft = s.AnchorLeft
const AnchorRight = s.AnchorRight
const AnchorStart = s.AnchorStart
const AnchorTop = s.AnchorTop
const AnchorTopEnd = s.AnchorTopEnd
const AnchorTopLeft = s.AnchorTopLeft
const AnchorTopRight = s.AnchorTopRight
const AnchorTopStart = s.AnchorTopStart

type Animation = n.Animation

const AutoCompleteList = n.AutoCompleteList

type Bitmap = n.Bitmap

const Center = s.Center

var Cmd = n.Cmd

type Color = s.Color

const Contain = n.Contain

type Content = n.Content

const Cover = n.Cover
const Ctrl = n.Ctrl

var CubicBezier = n.CubicBezier

type Cursor = s.CursorShape

const CursorCopy = s.CursorCopy
const CursorCrosshair = s.CursorCrosshair
const CursorDefault = s.CursorDefault
const CursorGrab = s.CursorGrab
const CursorGrabbing = s.CursorGrabbing
const CursorMove = s.CursorMove
const CursorNotAllowed = s.CursorNotAllowed
const CursorPointer = s.CursorPointer
const CursorResizeEW = s.CursorResizeEW
const CursorResizeNESW = s.CursorResizeNESW
const CursorResizeNS = s.CursorResizeNS
const CursorResizeNWSE = s.CursorResizeNWSE
const CursorText = s.CursorText
const CursorZoomIn = s.CursorZoomIn
const CursorZoomOut = s.CursorZoomOut

var DarkTheme = n.DarkTheme
var DecodeBitmap = n.DecodeBitmap
var DecodeBitmapScaled = n.DecodeBitmapScaled
var EaseIn = n.EaseIn
var EaseInOut = n.EaseInOut
var EaseOut = n.EaseOut

const End = s.End
const FillBox = n.FillBox

type FocusOptions = n.FocusOptions

var FontFamilies = n.FontFamilies

type FontFamily = n.FontFamily
type GradientStop = n.GradientStop

var Hex = s.Hex

const Horizontal = n.Horizontal

type ImageOptions = n.ImageOptions
type Key = n.Key

const Key0 = n.Key0
const Key1 = n.Key1
const Key2 = n.Key2
const Key3 = n.Key3
const Key4 = n.Key4
const Key5 = n.Key5
const Key6 = n.Key6
const Key7 = n.Key7
const Key8 = n.Key8
const Key9 = n.Key9
const KeyA = n.KeyA
const KeyB = n.KeyB
const KeyBack = n.KeyBack
const KeyBackquote = n.KeyBackquote
const KeyBackslash = n.KeyBackslash
const KeyBackspace = n.KeyBackspace
const KeyBracketLeft = n.KeyBracketLeft
const KeyBracketRight = n.KeyBracketRight
const KeyC = n.KeyC
const KeyComma = n.KeyComma
const KeyContextMenu = n.KeyContextMenu
const KeyD = n.KeyD
const KeyDelete = n.KeyDelete
const KeyDown = n.KeyDown
const KeyE = n.KeyE
const KeyEnd = n.KeyEnd
const KeyEnter = n.KeyEnter
const KeyEqual = n.KeyEqual
const KeyEscape = n.KeyEscape
const KeyF = n.KeyF
const KeyF1 = n.KeyF1
const KeyF10 = n.KeyF10
const KeyF11 = n.KeyF11
const KeyF12 = n.KeyF12
const KeyF2 = n.KeyF2
const KeyF3 = n.KeyF3
const KeyF4 = n.KeyF4
const KeyF5 = n.KeyF5
const KeyF6 = n.KeyF6
const KeyF7 = n.KeyF7
const KeyF8 = n.KeyF8
const KeyF9 = n.KeyF9
const KeyForward = n.KeyForward
const KeyG = n.KeyG
const KeyH = n.KeyH
const KeyHome = n.KeyHome
const KeyI = n.KeyI
const KeyJ = n.KeyJ
const KeyK = n.KeyK
const KeyL = n.KeyL
const KeyLeft = n.KeyLeft
const KeyM = n.KeyM
const KeyMinus = n.KeyMinus
const KeyN = n.KeyN
const KeyO = n.KeyO
const KeyP = n.KeyP
const KeyPageDown = n.KeyPageDown
const KeyPageUp = n.KeyPageUp
const KeyPeriod = n.KeyPeriod
const KeyQ = n.KeyQ
const KeyQuote = n.KeyQuote
const KeyR = n.KeyR
const KeyRight = n.KeyRight
const KeyS = n.KeyS
const KeySemicolon = n.KeySemicolon
const KeySlash = n.KeySlash
const KeySpace = n.KeySpace
const KeyT = n.KeyT
const KeyTab = n.KeyTab
const KeyU = n.KeyU
const KeyUnknown = n.KeyUnknown
const KeyUp = n.KeyUp
const KeyV = n.KeyV
const KeyW = n.KeyW
const KeyX = n.KeyX
const KeyY = n.KeyY
const KeyZ = n.KeyZ

var LightTheme = n.LightTheme

type LinearGradient = n.LinearGradient
type Modifiers = n.Modifiers

var MustParseSVG = n.MustParseSVG
var NewBitmap = n.NewBitmap
var Oklch = s.Oklch
var ParseSVG = n.ParseSVG

type Path = n.Path
type Point = n.Point
type Preferences = n.Preferences

var RGB = s.RGB
var RGBA = s.RGBA

type Rect = n.Rect

var RegisterFont = n.RegisterFont

const RightToLeft = n.RightToLeft

type Role = n.AccessRole

const RoleArticle = n.RoleArticle
const RoleButton = n.RoleButton
const RoleCell = n.RoleCell
const RoleCheckBox = n.RoleCheckBox
const RoleColumnHeader = n.RoleColumnHeader
const RoleDialog = n.RoleDialog
const RoleGrid = n.RoleGrid
const RoleGroup = n.RoleGroup
const RoleHeading = n.RoleHeading
const RoleImage = n.RoleImage
const RoleLink = n.RoleLink
const RoleListBox = n.RoleListBox
const RoleListItem = n.RoleListItem
const RoleMain = n.RoleMain
const RoleMenu = n.RoleMenu
const RoleMenuButton = n.RoleMenuButton
const RoleMenuItem = n.RoleMenuItem
const RoleMenuItemRadio = n.RoleMenuItemRadio
const RoleOption = n.RoleOption
const RolePopUpButton = n.RolePopUpButton
const RolePopup = n.RolePopup
const RoleProgress = n.RoleProgress
const RoleRadio = n.RoleRadio
const RoleRadioGroup = n.RoleRadioGroup
const RoleRegion = n.RoleRegion
const RoleRow = n.RoleRow
const RoleScroll = n.RoleScroll
const RoleSeparator = n.RoleSeparator
const RoleSlider = n.RoleSlider
const RoleSplitter = n.RoleSplitter
const RoleStatus = n.RoleStatus
const RoleSwitch = n.RoleSwitch
const RoleTab = n.RoleTab
const RoleTabList = n.RoleTabList
const RoleTable = n.RoleTable
const RoleText = n.RoleText
const RoleTextField = n.RoleTextField
const RoleToolbar = n.RoleToolbar
const RoleTreeItem = n.RoleTreeItem

var Rotation = n.Rotation

const RoundCap = n.RoundCap
const RoundJoin = n.RoundJoin

type SVG = n.SVG

var SafeToOpen = n.SafeToOpen
var Scaling = n.Scaling

type Scrollbar = n.Scrollbar
type ScrollbarState = n.ScrollbarState
type ScrollbarStyle = n.ScrollbarStyle

const Shift = n.Shift

var Smooth = n.Smooth

const SpaceBetween = s.SpaceBetween

type SpringOptions = n.SpringOptions

const Start = s.Start
const Stretch = s.Stretch
const Super = n.Super

type TesterOptions = n.TesterOptions
type TextInputClient = n.TextInputClient
type TextInputRange = n.TextInputRange
type TextInputSelection = n.TextInputSelection
type TextKey = n.TextKey
type TextLines = n.TextLines
type TextRange = n.TextRange
type TextShape = n.TextShape
type Theme = n.Theme
type TitleBar = n.TitleBar
type Toast = n.Toast

var Translation = n.Translation
var Transparent = s.Transparent
var UTF16ByteOffset = n.UTF16ByteOffset
var UTF16Len = n.UTF16Len

type VideoPlayer = n.VideoPlayer
type Transform = n.Matrix
type Anchor = s.Anchor
type Orientation = n.Orientation
type ImageSource = n.ImageSource
type Fit = n.Fit
type Easing = n.Easing
type ScrollIntoViewOptions = n.ScrollIntoViewOptions
type AutoComplete = n.AutoComplete
