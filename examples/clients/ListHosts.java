import platypus.ApiClient;
import platypus.api.HostsApi;
import platypus.model.HostResponse;

public class ListHosts {
    public static void main(String[] args) throws Exception {
        String token = System.getenv("PLATYPUS_TOKEN");
        ApiClient client = new ApiClient();
        client.updateBaseUri(System.getenv("PLATYPUS_SERVER"));
        client.setRequestInterceptor(request -> request.header("Authorization", "Bearer " + token));
        HostsApi hosts = new HostsApi(client);

        String cursor = null;
        do {
            var page = hosts.listHosts(HostsApi.APIListHostsRequest.newBuilder()
                    .pid(System.getenv("PLATYPUS_PROJECT")).limit(200L).cursor(cursor).build());
            for (HostResponse host : page.getHosts()) {
                System.out.println(host.getHostname() + (host.getOnline() ? " online" : " offline"));
            }
            cursor = page.getNextCursor();
        } while (cursor != null);
    }
}
