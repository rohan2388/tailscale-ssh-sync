# Run in a disposable Bash session with a fixture HOME.
set -e
_sshcomplete() { COMPREPLY=(regular-test *); }
complete -o default -o nospace -F _sshcomplete ssh
for pass in 1 2; do
 source <(sed -n '/^# >>> tailsync >>>/,/^# <<< tailsync <<</p' ~/.bashrc)
done
complete -p ssh | grep -q 'nospace.*-F _tailsync_ssh '
COMP_CWORD=1
for q in "" "alice-" "user@alice-"; do
 COMP_WORDS=(ssh "$q")
 _tailsync_ssh ssh "$q" ssh
 [[ " ${COMPREPLY[*]} " == *" regular-test "* ]]
 [[ ${#COMPREPLY[@]} == 2 ]]
 [[ " ${COMPREPLY[*]} " == *" ${q%%alice-*}alice-work "* ]]
done
