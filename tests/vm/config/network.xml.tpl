<network>
  <name>@NET_NAME@</name>
  <forward mode='nat'/>
  <bridge name='@BRIDGE@' stp='on' delay='0'/>
  <ip address='@PREFIX@.1' netmask='255.255.255.0'>
    <dhcp>
      <range start='@PREFIX@.100' end='@PREFIX@.200'/>
      <!-- tests/vm 固定地址：按 MAC 预留，IP 不交给 cloud-init；
           MAC 跨 lab 复用（各 lab 网络是独立 L2，互不冲突） -->
      <host mac='52:54:00:77:00:10' name='nas-builder' ip='@PREFIX@.10'/>
      <host mac='52:54:00:77:00:11' name='nas-a' ip='@PREFIX@.11'/>
      <host mac='52:54:00:77:00:12' name='nas-b' ip='@PREFIX@.12'/>
      <host mac='52:54:00:77:00:13' name='fixture-a' ip='@PREFIX@.13'/>
    </dhcp>
  </ip>
</network>
