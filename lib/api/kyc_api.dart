import 'dart:typed_data';

import 'api_client.dart';
import 'profile_api.dart';

/// A verification case (buddy identity or traveller passport).
class KycCase {
  KycCase({
    required this.id,
    required this.kind,
    required this.idType,
    required this.status,
    required this.nextStep,
    required this.decisionReason,
    this.idLast4,
  });

  final String id;
  final String kind; // buddy_identity | traveller_passport
  final String idType; // aadhaar | passport | voter_id | driving_licence
  final String status; // awaiting_user | processing | manual_review | approved | rejected | resubmission_required
  final String nextStep;
  final String decisionReason;
  final String? idLast4;

  bool get approved => status == 'approved';
  bool get pending => status == 'processing' || status == 'manual_review' || status == 'awaiting_user';
  bool get needsNewSubmission => status == 'rejected' || status == 'resubmission_required';

  String get statusLabel => switch (status) {
        'approved' => 'Verified',
        'manual_review' => 'Being reviewed',
        'processing' => 'Checking',
        'awaiting_user' => 'Waiting for you',
        'rejected' => 'Not approved',
        'resubmission_required' => 'Please send again',
        _ => status,
      };

  static KycCase? fromJson(Object? o) {
    if (o is! Map) return null;
    final j = o.cast<String, dynamic>();
    return KycCase(
      id: j['id'] as String,
      kind: j['kind'] as String? ?? '',
      idType: j['idType'] as String? ?? '',
      status: j['status'] as String? ?? '',
      nextStep: j['nextStep'] as String? ?? '',
      decisionReason: j['decisionReason'] as String? ?? '',
      idLast4: j['idLast4'] as String?,
    );
  }
}

class KycStatus {
  KycStatus(this.buddyIdentity, this.travellerPassport, this.badges, {this.digiLocker = true});
  final KycCase? buddyIdentity;
  final KycCase? travellerPassport;
  final List<String> badges;

  /// False while the server reviews every ID by hand: no Aadhaar option.
  final bool digiLocker;

  bool get verifiedBuddy => badges.contains('verified_buddy');
  bool get verifiedExplorer => badges.contains('verified_explorer');
}

/// Identity verification: buddies (Aadhaar via DigiLocker, or passport /
/// voter ID / driving licence + selfie) and travellers (passport).
class KycApi {
  KycApi(this._api) : _profile = ProfileApi(_api);
  final ApiClient _api;
  final ProfileApi _profile;

  Future<KycStatus> status() async {
    final j = (await _api.get('/v1/kyc/me') as Map).cast<String, dynamic>();
    return KycStatus(
      KycCase.fromJson(j['buddyIdentity']),
      KycCase.fromJson(j['travellerPassport']),
      [
        for (final b in (j['badges'] as List?) ?? const [])
          if (b is Map) b['badge'] as String,
      ],
      digiLocker: j['digiLocker'] != false,
    );
  }

  /// Passport, voter ID or driving licence. [back] is needed for voter ID
  /// and driving licence.
  Future<KycCase> submitDocument({
    required String idType,
    required String idNumber,
    required Uint8List front,
    Uint8List? back,
    required Uint8List selfie,
  }) async {
    final frontId = await _profile.upload('kyc_document', front);
    final backId = back == null ? null : await _profile.upload('kyc_document', back);
    final selfieId = await _profile.upload('kyc_selfie', selfie);
    return KycCase.fromJson(await _api.post('/v1/kyc/cases', body: {
      'idType': idType,
      'idNumber': idNumber,
      'frontUploadId': frontId,
      'backUploadId': ?backId,
      'selfieUploadId': selfieId,
    }))!;
  }

  /// Aadhaar: uploads the selfie and returns the DigiLocker page to open.
  Future<String> startDigiLocker(Uint8List selfie) async {
    final selfieId = await _profile.upload('kyc_selfie', selfie);
    final j = (await _api.post('/v1/kyc/digilocker/start', body: {'selfieUploadId': selfieId}) as Map)
        .cast<String, dynamic>();
    return j['redirectUrl'] as String;
  }

  Future<KycCase> submitPassport({
    required String passportNumber,
    required String issuingCountry,
    required DateTime expiryDate,
    required Uint8List page,
  }) async {
    final pageId = await _profile.upload('passport_page', page);
    return KycCase.fromJson(await _api.post('/v1/kyc/passport', body: {
      'passportNumber': passportNumber,
      'issuingCountry': issuingCountry,
      'expiryDate': ProfileApi.isoDate(expiryDate),
      'pageUploadId': pageId,
    }))!;
  }
}
