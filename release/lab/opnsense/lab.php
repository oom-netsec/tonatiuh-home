<?php
/*
 * Run once on the OPNsense console: php lab.php <lan address> <range start> <range end> <user> <password> <root password>.
 * Sets the lab's LAN and Dnsmasq range, turns packet filtering off (the lab network is isolated; management reaches the API
 * through WAN), gives root a per-run password, and adds a user with only the privileges a reader needs, plus an API key.
 * Prints «LABKEY <key> <secret>» once; the box keeps the secret only as a crypt hash.
 */
require_once('script/load_phalcon.php');
require_once('config.inc');

use OPNsense\Core\Config;

[, $lan, $desde, $hasta, $nombre, $clave, $raiz] = $argv;

$c = Config::getInstance()->object();
$c->interfaces->lan->ipaddr = $lan;
$c->interfaces->lan->subnet = '24';
unset($c->interfaces->wan->blockpriv);
unset($c->interfaces->wan->blockbogons);
$c->system->disablefilter = 'enabled';
foreach ($c->dnsmasq->dhcp_ranges as $r) {
    if (strpos((string)$r->start_addr, '.') !== false) {
        $r->start_addr = $desde;
        $r->end_addr = $hasta;
    }
}
Config::getInstance()->save();

$m = new OPNsense\Auth\User();
foreach ($m->user->iterateItems() as $r) {
    if ((string)$r->name === 'root') {
        $r->password = $m->generatePasswordHash($raiz);   // not the image's well-known default
    }
}
$u = $m->user->Add();
$u->name = $nombre;
$u->descr = 'Tonatiuh lab reader';
$u->scope = 'user';
$u->password = $m->generatePasswordHash($clave);
// a reader's privileges: DHCP leases (OPNsense has no lease privilege apart from the Dnsmasq one) and interface status
$u->priv = 'page-services-dnsforwarder,page-status-interfaces';
$k = $u->apikeys->add();
$m->serializeToConfig();
Config::getInstance()->save();
printf("LABKEY %s %s\n", $k['key'], $k['secret']);
