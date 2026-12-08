# Screenshot of headquarters for the README. Run it with record.sh:
#   TAPE=screenshot.tape record.sh FIXTURES

Output screenshot.gif

Require headquarters

Set Shell "bash"
Set FontFamily "MesloLGS Nerd Font Mono"
Set FontSize 14
Set Width 2000
Set Height 760
Set Padding 16
Set Theme "Catppuccin Mocha"
Set WindowBar Colorful
Set CursorBlink false

Hide
Type "source ./env.sh && clear && headquarters"
Enter
Sleep 3s

# Default tree: mark four repositories of Commerce, put the cursor on the
# diverged feedback-widget, and fetch the marked rows; the footer shows the
# progress bar while the operations view is closed.
Down
Type " "
Down
Type " "
Down 2
Type " "
Down
Type " "
Type "]"
Down
Sleep 1s
Type "f"
Sleep 200ms
Escape
Sleep 400ms
Show
Sleep 100ms
Screenshot screenshot.png
Sleep 200ms
