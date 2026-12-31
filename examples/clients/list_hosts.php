<?php
require 'php/vendor/autoload.php';

$config = (new Platypus\Configuration())
    ->setHost(getenv('PLATYPUS_SERVER'))
    ->setApiKey('Authorization', getenv('PLATYPUS_TOKEN'))
    ->setApiKeyPrefix('Authorization', 'Bearer');
$hosts = new Platypus\Api\HostsApi(new GuzzleHttp\Client(['verify' => getenv('PLATYPUS_CA') ?: true]), $config);

$cursor = null;
do {
    $page = $hosts->listHosts(getenv('PLATYPUS_PROJECT'), limit: 200, cursor: $cursor);
    foreach ($page->getHosts() as $host) {
        echo $host->getHostname(), $host->getOnline() ? " online\n" : " offline\n";
    }
    $cursor = $page->getNextCursor();
} while ($cursor !== null);
