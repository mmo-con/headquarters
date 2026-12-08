# Demo of headquarters for the README. Run it with record.sh, which provides
# env.sh and the anonymized repositories. The configuration of the fixtures
# opens the tree with Commerce, Customer Experience, Logistics, Payments, and
# Security expanded, in the default theme with nerd icons.

Output demo.gif

Require headquarters

Set Shell "bash"
Set FontFamily "MesloLGS Nerd Font Mono"
Set FontSize 15
Set Width 1640
Set Height 900
Set Padding 16
Set Theme "Catppuccin Mocha"
Set WindowBar Colorful
Set TypingSpeed 90ms
Set CursorBlink false

Hide
Type "source ./env.sh && clear"
Enter
Sleep 500ms
Show

Type "headquarters"
Sleep 500ms
Enter
Sleep 2.5s

# Walk down the tree; the detail panel follows the cursor.
Down@450ms 5
Sleep 1.5s
Type "]"
Sleep 600ms
Down
Sleep 2s

# Tab focuses the commits of the detail panel; the commit box replaces the
# table. Tab moves on to the next section.
Tab
Sleep 2.5s
Down@700ms 2
Sleep 1.5s
Tab
Sleep 2s
Escape
Sleep 1s

# Text filter with suggestions; Tab completes the token.
Type "/"
Sleep 400ms
Type@150ms "branch:fea"
Sleep 1.5s
Tab
Sleep 1.5s
Enter
Sleep 2s
Escape
Sleep 1s

# Mark the Commerce family and license-scanner, whose index is broken. The
# fetch shows the progress bar and ends with a failed row in red; the
# update confirmation groups the rows, and its bar ends with completed and
# skipped rows.
Type "g"
Sleep 600ms
Type " "
Sleep 800ms
Type "]"
Sleep 300ms
Type "]"
Sleep 300ms
Type "]"
Sleep 500ms
Right
Sleep 800ms
Down@300ms 4
Sleep 500ms
Type " "
Sleep 1.5s
Type "f"
Sleep 700ms
Sleep 3s
Up
Sleep 2.5s
Escape
Sleep 800ms
Type "u"
Sleep 3.5s
Enter
Sleep 4s
Down@600ms 2
Sleep 2s
Escape
Sleep 1s
Type "A"
Sleep 1s

# Branch cleanup: merged branches go, the others are kept with a reason.
Type "g"
Sleep 500ms
Down@300ms 6
Sleep 800ms
Type "d"
Sleep 3.5s
Enter
Sleep 3s
Escape
Sleep 1s

# Help.
Type "?"
Sleep 3.5s
Escape
Sleep 800ms
Type "q"
Sleep 1.2s
