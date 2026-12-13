# Demo of headquarters for the README. Run it with record.sh, which provides
# env.sh and the anonymized repositories. config.toml next to this tape
# opens the tree with Commerce, Customer Experience, Logistics, Payments, and
# Security expanded, in the default theme with nerd icons.
#
# The size of the GIF depends on the number of scenes, not on its length: a
# dialog that opens or closes changes the whole picture and costs 20 to 60
# kB, waiting costs nothing. The terminal is just wide enough for the detail
# panel beside the table, and the demo ends in a dialog. compress.sh, which
# makes the GIF from the frames, has the size limit.

Output frames/

Require headquarters

Set Shell "bash"
Set FontFamily "MesloLGS Nerd Font Mono"
Set FontSize 11
Set Width 1064
Set Height 464
Set Padding 0
Set Theme "Catppuccin Mocha"
Set CursorBlink false

Hide
Type "source ./env.sh && clear && headquarters"
Enter
Sleep 3s
Show
Sleep 1.4s

# Update the Commerce family under the cursor: the confirmation lists the
# incoming commits, the fetch shows the progress bar, and the result groups
# the updated and the skipped repositories.
Type "u"
Sleep 2.2s
Enter
Sleep 3.6s
Escape
Sleep 600ms

# The changed files of wishlist-service, the last row of Commerce: Tab
# focuses them, and the box shows the diff of the fourth, drawn by
# headquarters itself, since the demo configures no diff renderer. The
# launcher menu then offers what fits the file. Nothing is launched: a
# program would take the whole terminal and change the picture twice.
Down@60ms 11
Sleep 800ms
Tab
Sleep 600ms
Down@200ms 3
Sleep 2.4s
Type "o"
Sleep 2.2s
Escape
Sleep 400ms
Escape
Sleep 400ms

# Branch cleanup of loyalty-service: merged branches go, the others are kept
# with a reason.
Up@60ms 5
Sleep 400ms
Type "d"
Sleep 2.6s
Enter
Sleep 2.6s
