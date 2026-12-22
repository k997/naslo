#!/bin/bash
# Office 外部打开的宿主侧取证器(naslo-uk7o):与 integration_test/
# preview_device_test.dart 的 docx 场景并行运行——
#   bash integration_test/wps_picker.sh &
#   flutter test integration_test/preview_device_test.dart -d <device>
# 轮询前台窗口;出现系统选择器后 uiautomator 定位 cn.wps 行并点选;
# WPS 前台后抓 dumpsys 焦点 + 截图 + logcat 旁证,存 /tmp/naslo-wps-evidence/。
ADB="adb -s 10.0.0.235:5555"
EVID=/tmp/naslo-wps-evidence
mkdir -p $EVID
picked=0
wps_seen=0
end=$((SECONDS+240))
while [ $SECONDS -lt $end ]; do
  focus=$($ADB shell dumpsys window 2>/dev/null | grep -m1 "mCurrentFocus" | sed 's/.*u0 //')
  echo "$(date +%H:%M:%S) $focus" >> $EVID/activities.log
  if [ $picked -eq 0 ] && echo "$focus" | grep -qE "ResolverActivity|ChooserActivity"; then
    picked=1
    echo "RESOLVER detected" >> $EVID/activities.log
    sleep 1
    $ADB exec-out uiautomator dump /dev/tty 2>/dev/null > $EVID/ui.xml
    bounds=$(python3 - <<'PY'
import re
try:
    xml=open('/tmp/naslo-wps-evidence/ui.xml',errors='replace').read()
except Exception:
    raise SystemExit
for n in xml.split('<node'):
    if 'wps' in n.lower():
        m=re.search(r'bounds="\[(\d+),(\d+)\]\[(\d+),(\d+)\]"',n)
        if m:
            x1,y1,x2,y2=map(int,m.groups())
            print((x1+x2)//2,(y1+y2)//2)
            break
PY
)
    if [ -n "$bounds" ]; then
      read x y <<< "$bounds"
      echo "TAPPING WPS at $x,$y" >> $EVID/activities.log
      $ADB shell input tap $x $y
    fi
  fi
  if [ $wps_seen -eq 0 ] && echo "$focus" | grep -qi "cn.wps"; then
    wps_seen=1
    echo "WPS FOREGROUND: $focus" >> $EVID/activities.log
    sleep 3
    $ADB exec-out screencap -p > $EVID/wps-foreground.png
    $ADB shell dumpsys window 2>/dev/null | grep -m1 "mCurrentFocus" > $EVID/wps-focus.txt
    $ADB shell "logcat -d" 2>/dev/null | grep -iE "CHOOSER|ACTION_VIEW.*docx|cn.wps" | tail -5 >> $EVID/activities.log
    break
  fi
  sleep 2
done
echo "poll done picked=$picked wps=$wps_seen" >> $EVID/activities.log
