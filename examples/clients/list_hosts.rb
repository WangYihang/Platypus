require "uri"
require "platypus"

server = URI(ENV.fetch("PLATYPUS_SERVER"))
config = Platypus::Configuration.new do |c|
  c.scheme = server.scheme
  c.host = "#{server.host}:#{server.port}"
  c.api_key["Authorization"] = ENV.fetch("PLATYPUS_TOKEN")
  c.api_key_prefix["Authorization"] = "Bearer"
  c.ssl_ca_cert = ENV["PLATYPUS_CA"]
end
hosts = Platypus::HostsApi.new(Platypus::ApiClient.new(config))

cursor = nil
loop do
  page = hosts.list_hosts(ENV.fetch("PLATYPUS_PROJECT"), limit: 200, cursor: cursor)
  page.hosts.each { |host| puts "#{host.hostname} #{host.online ? 'online' : 'offline'}" }
  break unless (cursor = page.next_cursor)
end
