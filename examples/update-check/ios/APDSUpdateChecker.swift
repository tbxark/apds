// APDSUpdateChecker asks an APDS server whether a newer build of this app is
// published. Copy this file into an iOS 16+ app; it needs only Foundation.
//
//     let checker = APDSUpdateChecker(server: URL(string: "https://apps.example.com")!)
//     if let update = try await checker.check() {
//         // Show update.bundleVersion and update.releaseNotes, then:
//         await UIApplication.shared.open(update.installURL)
//     }
//
// The install page needs HTTPS for iOS to install from it, and password-protected
// projects never report updates.

import Foundation

/// A newer build published on the server.
public struct APDSUpdate: Decodable, Sendable {
    public let uploadID: String
    public let bundleVersion: String
    public let buildNumber: String
    public let releaseNotes: String
    public let fileSize: Int64
    /// The build's install page. Open it in Safari to install.
    public let installURL: URL
    public let readyAt: String

    enum CodingKeys: String, CodingKey {
        case uploadID = "upload_id"
        case bundleVersion = "bundle_version"
        case buildNumber = "build_number"
        case releaseNotes = "release_notes"
        case fileSize = "file_size"
        case installURL = "install_url"
        case readyAt = "ready_at"
    }
}

public struct APDSUpdateChecker: Sendable {
    public let server: URL
    public let session: URLSession

    public init(server: URL, session: URLSession = .shared) {
        self.server = server
        self.session = session
    }

    /// Returns the newer build, or nil when this build is the latest or the
    /// server has no published build for this app.
    public func check(bundle: Bundle = .main) async throws -> APDSUpdate? {
        guard let bundleID = bundle.bundleIdentifier else { return nil }
        let info = bundle.infoDictionary ?? [:]
        var components = URLComponents(url: server.appending(path: "updates"), resolvingAgainstBaseURL: false)
        components?.queryItems = [
            URLQueryItem(name: "platform", value: "ios"),
            URLQueryItem(name: "bundle_id", value: bundleID),
            URLQueryItem(name: "bundle_version", value: info["CFBundleShortVersionString"] as? String ?? ""),
            URLQueryItem(name: "build_number", value: info["CFBundleVersion"] as? String ?? ""),
        ]
        guard let url = components?.url else { throw URLError(.badURL) }
        let (data, response) = try await session.data(from: url)
        guard (response as? HTTPURLResponse)?.statusCode == 200 else {
            throw URLError(.badServerResponse)
        }
        let reply = try JSONDecoder().decode(Reply.self, from: data)
        return reply.updateAvailable ? reply.latest : nil
    }

    private struct Reply: Decodable {
        let updateAvailable: Bool
        let latest: APDSUpdate?

        enum CodingKeys: String, CodingKey {
            case updateAvailable = "update_available"
            case latest
        }
    }
}
